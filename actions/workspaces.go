package actions

import (
	"context"
	"net/http"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

const maxWorkspacesPerUser = 10

type starterBot struct {
	role         string
	name         string
	instructions string
	tools        []string
	apps         []string
	shape        string
	color        string
}

func CreateWorkspace(ctx context.Context, userID, name, icon, timeZone string) (string, error) {
	var workspaceID string
	err := db.Transaction(ctx, func(txCtx context.Context) error {
		count, err := model.Query[models.Workspace]().WhereEq("owner_id", userID).Count(txCtx)
		if err != nil {
			return err
		}
		if count >= maxWorkspacesPerUser {
			return userError(http.StatusUnprocessableEntity, "你已达到 10 个工作空间的上限。")
		}
		if timeZone != "" {
			user, err := model.Find[models.User](txCtx, userID)
			if err != nil {
				return err
			}
			if err := model.Update(txCtx, &user, db.Values{"timezone": timeZone}); err != nil {
				return err
			}
		}

		workspace := models.Workspace{OwnerID: userID, Name: name, Icon: icon}
		if err := model.Create(txCtx, &workspace); err != nil {
			return err
		}
		workspaceID = workspace.ID

		departments, err := createStarterDepartments(txCtx, workspace.ID)
		if err != nil {
			return err
		}
		return createStarterBots(txCtx, workspace.ID, departments)
	})
	return workspaceID, err
}

func createStarterDepartments(ctx context.Context, workspaceID string) (map[string]string, error) {
	specs := []struct {
		key   string
		name  string
		kind  string
		floor int
	}{
		{key: "head", name: "总控办公室", kind: "head", floor: 4},
		{key: "assistant", name: "助理", kind: "assistant", floor: 3},
		{key: "research", name: "研究", kind: "research", floor: 2},
		{key: "engineering", name: "工程", kind: "engineering", floor: 1},
	}
	ids := make(map[string]string, len(specs))
	for _, spec := range specs {
		department := models.Department{
			WorkspaceID: workspaceID, Name: spec.name, Kind: spec.kind, FloorIndex: spec.floor,
		}
		if err := model.Create(ctx, &department); err != nil {
			return nil, err
		}
		ids[spec.key] = department.ID
	}
	return ids, nil
}

func createStarterBots(ctx context.Context, workspaceID string, departments map[string]string) error {
	base := []string{"notes.read", "notes.write", "ask_user", "task.update", "task.complete"}
	with := func(extra ...string) []string {
		return append(append([]string{}, base...), extra...)
	}
	allApps := []string{"*"}
	noApps := []string{}
	starters := []starterBot{
		{
			role: "head", name: "幕僚长",
			instructions: "规划用户需求，拆成任务并交给合适的楼层。团队缺少能力时，提议创建新的 Bot 或部门。",
			tools:        with("assign_task", "propose_bot", "propose_department"),
			apps:         noApps, shape: "sphere", color: "#5c8fd6",
		},
		{
			role: "lead", name: "收件箱助手",
			instructions: "整理收件箱、起草回复并管理日程。发送任何内容前都必须先征求确认。",
			tools:        with("assign_task", "gmail.search", "gmail.read", "gmail.draft", "gmail.send", "calendar.list", "calendar.create_event"),
			apps:         allApps, shape: "sphere", color: "#e3a857",
		},
		{
			role: "worker", name: "每日简报",
			instructions: "根据邮件和日程生成简短的每日早报。",
			tools:        with("gmail.search", "gmail.read", "calendar.list"),
			apps:         allApps, shape: "cube", color: "#7fb5a0",
		},
		{
			role: "lead", name: "研究员",
			instructions: "负责研究需求：搜索网页、读取页面，并把较大的问题拆分给研究楼层。",
			tools:        with("assign_task", "web.search", "browser.extract"),
			apps:         allApps, shape: "diamond", color: "#8e7cc3",
		},
		{
			role: "worker", name: "价格监控",
			instructions: "监控商品价格，并在低于阈值时报告。",
			tools:        with("browser.extract", "watch.add", "watch.check"),
			apps:         allApps, shape: "capsule", color: "#d9775f",
		},
		{
			role: "lead", name: "技术主管",
			instructions: "拆分工程任务，评审执行 Bot 的 Pull Request，并在合并前征求确认。",
			tools:        with("assign_task", "repo.list", "code.run_task", "pr.open_draft", "pr.merge"),
			apps:         allApps, shape: "cube", color: "#3b3a45",
		},
		{
			role: "worker", name: "工程师",
			instructions: "在沙箱中完成指定任务并创建草稿 Pull Request。",
			tools:        with("code.run_task", "pr.open_draft"),
			apps:         allApps, shape: "capsule", color: "#5c8fd6",
		},
	}
	departmentKeys := []string{"head", "assistant", "assistant", "research", "research", "engineering", "engineering"}
	for index, starter := range starters {
		bot := models.Bot{
			WorkspaceID: workspaceID, DepartmentID: departments[departmentKeys[index]],
			Role: starter.role, Name: starter.name, Instructions: starter.instructions,
			ToolKeys: db.NewJSON(starter.tools), AppKeys: db.NewJSON(starter.apps),
			Model:  "deepseek-chat",
			Avatar: db.NewJSON(models.Avatar{Shape: starter.shape, Color: starter.color}),
			Status: "resting", StatusDetail: "休息中",
		}
		if err := model.Create(ctx, &bot); err != nil {
			return err
		}
	}
	return nil
}
