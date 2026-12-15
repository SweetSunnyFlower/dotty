package actions

import (
	"context"
	"net/http"
	"sort"
	"strings"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

type BotInput struct {
	Name         string
	DepartmentID string
	Role         string
	Shape        string
	Color        string
	Instructions string
	Tools        []string
	Apps         []string
	Model        string
}

func CreateDepartment(ctx context.Context, workspaceID, name, color, description, kind string) (*models.Department, error) {
	var created models.Department
	err := db.Transaction(ctx, func(txCtx context.Context) error {
		var head models.Department
		found := false
		departments, err := model.Query[models.Department]().WhereEq("workspace_id", workspaceID).Get(txCtx)
		if err != nil {
			return err
		}
		for _, department := range departments {
			if department.Kind == "head" {
				head = department
				found = true
				break
			}
		}
		if !found {
			return userError(http.StatusUnprocessableEntity, "工作空间缺少总裁办公室，无法添加楼层。")
		}
		floorIndex := head.FloorIndex
		if err := model.Update(txCtx, &head, db.Values{"floor_index": head.FloorIndex + 1}); err != nil {
			return err
		}
		created = models.Department{
			WorkspaceID: workspaceID, Name: name, Kind: kind, FloorIndex: floorIndex,
			Color: &color, Description: description,
		}
		return model.Create(txCtx, &created)
	})
	if err != nil {
		return nil, err
	}
	return &created, nil
}

func ReorderDepartments(ctx context.Context, workspaceID string, bottomUp []string) error {
	return db.Transaction(ctx, func(txCtx context.Context) error {
		departments, err := model.Query[models.Department]().WhereEq("workspace_id", workspaceID).Get(txCtx)
		if err != nil {
			return err
		}
		byID := make(map[string]models.Department, len(departments))
		var head *models.Department
		nonHead := 0
		for index := range departments {
			department := departments[index]
			byID[department.ID] = department
			if department.Kind == "head" {
				head = &departments[index]
			} else {
				nonHead++
			}
		}
		if head == nil || len(bottomUp) != nonHead {
			return userError(http.StatusUnprocessableEntity, "楼层顺序无效，请刷新后重试。")
		}
		seen := make(map[string]bool, len(bottomUp))
		for _, id := range bottomUp {
			department, ok := byID[id]
			if !ok || department.Kind == "head" || seen[id] {
				return userError(http.StatusUnprocessableEntity, "楼层顺序无效，请刷新后重试。")
			}
			seen[id] = true
		}
		for index, id := range bottomUp {
			department := byID[id]
			if err := model.Update(txCtx, &department, db.Values{"floor_index": index + 1}); err != nil {
				return err
			}
		}
		return model.Update(txCtx, head, db.Values{"floor_index": nonHead + 1})
	})
}

func DeleteDepartment(ctx context.Context, workspaceID, departmentID string, moveBotsTo *string) error {
	return db.Transaction(ctx, func(txCtx context.Context) error {
		department, err := model.Find[models.Department](txCtx, departmentID)
		if err != nil {
			return err
		}
		if department.WorkspaceID != workspaceID {
			return &db.NotFoundError{Table: "departments"}
		}
		if department.Kind == "head" {
			return userError(http.StatusUnprocessableEntity, "总裁办公室楼层不能删除。")
		}

		if moveBotsTo != nil && strings.TrimSpace(*moveBotsTo) != "" {
			target, err := model.Find[models.Department](txCtx, strings.TrimSpace(*moveBotsTo))
			if err != nil {
				if db.IsNotFound(err) {
					return userError(http.StatusUnprocessableEntity, "请选择当前工作空间内的其他楼层。")
				}
				return err
			}
			if target.WorkspaceID != workspaceID || target.ID == department.ID {
				return userError(http.StatusUnprocessableEntity, "请选择当前工作空间内的其他楼层。")
			}
			targetHasLead, err := model.Query[models.Bot]().
				WhereEq("department_id", target.ID).
				WhereEq("role", "lead").
				Exists(txCtx)
			if err != nil {
				return err
			}
			if target.Kind == "head" || targetHasLead {
				if _, err := model.Query[models.Bot]().
					WhereEq("department_id", department.ID).
					WhereEq("role", "lead").
					Update(txCtx, db.Values{"role": "worker"}); err != nil {
					return err
				}
			}
			if _, err := model.Query[models.Bot]().
				WhereEq("department_id", department.ID).
				Update(txCtx, db.Values{"department_id": target.ID}); err != nil {
				return err
			}
		} else if _, err := model.Query[models.Bot]().
			WhereEq("department_id", department.ID).Delete(txCtx); err != nil {
			return err
		}

		if err := model.Delete(txCtx, &department); err != nil {
			return err
		}
		remaining, err := model.Query[models.Department]().WhereEq("workspace_id", workspaceID).Get(txCtx)
		if err != nil {
			return err
		}
		sort.SliceStable(remaining, func(i, j int) bool {
			leftHead := remaining[i].Kind == "head"
			rightHead := remaining[j].Kind == "head"
			if leftHead != rightHead {
				return !leftHead
			}
			return remaining[i].FloorIndex < remaining[j].FloorIndex
		})
		for index := range remaining {
			value := remaining[index]
			next := index + 1
			if value.FloorIndex == next {
				continue
			}
			if err := model.Update(txCtx, &value, db.Values{"floor_index": next}); err != nil {
				return err
			}
		}
		return nil
	})
}

func SaveBot(ctx context.Context, workspaceID string, botID *string, input BotInput) (string, error) {
	var savedID string
	err := db.Transaction(ctx, func(txCtx context.Context) error {
		department, err := model.Find[models.Department](txCtx, input.DepartmentID)
		if err != nil {
			if db.IsNotFound(err) {
				return userError(http.StatusUnprocessableEntity, "请选择当前工作空间内的楼层。")
			}
			return err
		}
		if department.WorkspaceID != workspaceID {
			return userError(http.StatusUnprocessableEntity, "请选择当前工作空间内的楼层。")
		}

		var existing *models.Bot
		if botID != nil && *botID != "" {
			bot, err := model.Find[models.Bot](txCtx, *botID)
			if err != nil {
				if db.IsNotFound(err) {
					return userError(http.StatusNotFound, "这个 Bot 已不存在。")
				}
				return err
			}
			if bot.WorkspaceID != workspaceID {
				return userError(http.StatusNotFound, "这个 Bot 已不存在。")
			}
			existing = &bot
			if bot.Role == "head" {
				input.Role = "head"
				input.DepartmentID = bot.DepartmentID
				department, err = model.Find[models.Department](txCtx, input.DepartmentID)
				if err != nil {
					return err
				}
			}
		}
		if input.Role == "head" && (existing == nil || existing.Role != "head") {
			return userError(http.StatusUnprocessableEntity, "一个工作空间只能有一个总裁 Bot。")
		}
		if input.Role == "head" && department.Kind != "head" {
			return userError(http.StatusUnprocessableEntity, "总裁 Bot 必须位于总裁办公室。")
		}
		if input.Role == "lead" && department.Kind == "head" {
			return userError(http.StatusUnprocessableEntity, "总裁办公室只能有总裁 Bot。")
		}
		if input.Role == "lead" {
			leads, err := model.Query[models.Bot]().
				WhereEq("department_id", department.ID).
				WhereEq("role", "lead").
				Get(txCtx)
			if err != nil {
				return err
			}
			for index := range leads {
				lead := leads[index]
				if existing != nil && lead.ID == existing.ID {
					continue
				}
				if err := model.Update(txCtx, &lead, db.Values{"role": "worker"}); err != nil {
					return err
				}
			}
		}

		avatar := models.Avatar{Shape: input.Shape, Color: strings.ToLower(input.Color)}
		if existing == nil {
			bot := models.Bot{
				WorkspaceID: workspaceID, DepartmentID: department.ID, Role: input.Role,
				Name: input.Name, Instructions: input.Instructions,
				ToolKeys: db.NewJSON(input.Tools), AppKeys: db.NewJSON(input.Apps),
				Model: input.Model, Avatar: db.NewJSON(avatar),
				Status: "resting", StatusDetail: "休息中",
			}
			if err := model.Create(txCtx, &bot); err != nil {
				return err
			}
			savedID = bot.ID
			return nil
		}
		if err := model.Update(txCtx, existing, db.Values{
			"department_id": department.ID,
			"role":          input.Role,
			"name":          input.Name,
			"instructions":  input.Instructions,
			"tool_keys":     db.NewJSON(input.Tools),
			"app_keys":      db.NewJSON(input.Apps),
			"avatar":        db.NewJSON(avatar),
			"model":         input.Model,
		}); err != nil {
			return err
		}
		savedID = existing.ID
		return nil
	})
	return savedID, err
}

func DeleteBot(ctx context.Context, workspaceID, botID string) error {
	bot, err := model.Find[models.Bot](ctx, botID)
	if err != nil {
		return err
	}
	if bot.WorkspaceID != workspaceID {
		return &db.NotFoundError{Table: "bots"}
	}
	if bot.Role == "head" {
		return userError(http.StatusUnprocessableEntity, "总裁 Bot 不能删除。")
	}
	return model.Delete(ctx, &bot)
}
