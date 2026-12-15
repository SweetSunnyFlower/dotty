package tasks

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
	"app/policies"
	"app/support/api"
)

const maxTreeDepth = 3

type Detail struct {
	ID             string                   `json:"id"`
	Title          string                   `json:"title"`
	Body           string                   `json:"body"`
	Status         string                   `json:"status"`
	Source         string                   `json:"source"`
	Depth          int                      `json:"depth"`
	AssigneeBotID  *string                  `json:"assigneeBotId"`
	CreatedByBotID *string                  `json:"createdByBotId"`
	ParentTaskID   *string                  `json:"parentTaskId"`
	Result         *db.JSON[map[string]any] `json:"result"`
	CreatedAt      time.Time                `json:"createdAt"`
	UpdatedAt      time.Time                `json:"updatedAt"`
}

type ThreadItem struct {
	Kind   string    `json:"kind"`
	ID     string    `json:"id"`
	At     time.Time `json:"at"`
	BotID  *string   `json:"botId"`
	TaskID *string   `json:"taskId"`
	Type   string    `json:"type,omitempty"`
	Text   string    `json:"text"`
}

type messageRow struct {
	ID        string                 `db:"id"`
	BotID     string                 `db:"bot_id"`
	UIID      *string                `db:"ui_id"`
	Parts     db.JSON[[]messagePart] `db:"parts"`
	CreatedAt time.Time              `db:"created_at"`
}

type messagePart struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type StatusInput struct {
	Status string `json:"status"`
}

func (f *StatusInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Status, rule.Required, rule.In("backlog", "doing", "waiting_on_me", "done")),
	)
}

func Show(r *web.Request) *web.Response {
	payload, err := LoadDetail(r, r.PathValue("task"))
	if err != nil {
		if db.IsNotFound(err) || isDenied(err) {
			return api.RequestError(r, http.StatusNotFound, "任务不存在，或者你没有访问权限。", "")
		}
		return web.Fail(err)
	}
	return web.JSON(payload)
}

func LoadDetail(ctx context.Context, taskID string) (map[string]any, error) {
	if _, err := uuid.Parse(taskID); err != nil {
		return nil, &db.NotFoundError{Table: "tasks"}
	}
	root, err := model.Find[models.Task](ctx, taskID)
	if err != nil {
		return nil, err
	}
	workspace, err := actions.WorkspaceByID(ctx, root.WorkspaceID)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(ctx, policies.ViewWorkspace(workspace)); err != nil {
		return nil, err
	}

	tree := []models.Task{root}
	frontier := []string{root.ID}
	for level := 0; level < maxTreeDepth && len(frontier) > 0; level++ {
		children, err := model.Query[models.Task]().
			WhereEq("workspace_id", root.WorkspaceID).
			WhereIn("parent_task_id", frontier).
			Get(ctx)
		if err != nil {
			return nil, err
		}
		if len(children) == 0 {
			break
		}
		tree = append(tree, children...)
		frontier = make([]string, 0, len(children))
		for _, child := range children {
			frontier = append(frontier, child.ID)
		}
	}

	ids := make([]string, 0, len(tree))
	for _, task := range tree {
		ids = append(ids, task.ID)
	}

	activityRows, err := model.Query[models.Activity]().
		WhereIn("task_id", ids).
		Oldest("created_at").
		Limit(300).
		Get(ctx)
	if err != nil {
		return nil, err
	}

	messages, err := loadReports(ctx, root.WorkspaceID, ids)
	if err != nil {
		return nil, err
	}

	thread := make([]ThreadItem, 0, len(activityRows)+len(messages))
	for _, row := range activityRows {
		thread = append(thread, ThreadItem{
			Kind:   "activity",
			ID:     row.ID,
			At:     row.CreatedAt,
			BotID:  row.BotID,
			TaskID: row.TaskID,
			Type:   row.Type,
			Text:   row.Summary,
		})
	}
	for _, row := range messages {
		texts := make([]string, 0, len(row.Parts.V))
		for _, part := range row.Parts.V {
			if part.Type == "text" {
				texts = append(texts, part.Text)
			}
		}
		botID := row.BotID
		thread = append(thread, ThreadItem{
			Kind:   "report",
			ID:     row.ID,
			At:     row.CreatedAt,
			BotID:  &botID,
			TaskID: taskIDFromUIID(row.UIID, root.ID),
			Text:   strings.Join(texts, "\n"),
		})
	}
	sort.SliceStable(thread, func(i, j int) bool {
		return thread[i].At.Before(thread[j].At)
	})

	var parent *Detail
	if root.ParentTaskID != nil {
		parentTask, err := model.Query[models.Task]().
			WhereEq("id", *root.ParentTaskID).
			WhereEq("workspace_id", root.WorkspaceID).
			First(ctx)
		if err != nil {
			if !db.IsNotFound(err) {
				return nil, err
			}
		} else {
			view := toDetail(parentTask)
			parent = &view
		}
	}

	subtasks := make([]Detail, 0, len(tree)-1)
	for _, task := range tree[1:] {
		subtasks = append(subtasks, toDetail(task))
	}

	return map[string]any{
		"ok":       true,
		"task":     toDetail(root),
		"subtasks": subtasks,
		"parent":   parent,
		"thread":   thread,
	}, nil
}

func isDenied(err error) bool {
	_, denied := errors.AsType[*auth.Denial](err)
	return denied
}

func UpdateStatus(r *web.Request) *web.Response {
	form, err := r.Validate[StatusInput]()
	if err != nil {
		return web.Fail(err)
	}
	taskID := r.PathValue("task")
	if form.Status == "doing" || form.Status == "waiting_on_me" {
		return api.RequestError(r, http.StatusUnprocessableEntity, "“进行中”和“待我处理”由 Bot 和审批流程自动维护。", "")
	}
	if _, err := uuid.Parse(taskID); err != nil {
		return api.RequestError(r, http.StatusNotFound, "任务不存在，或者你没有访问权限。", "")
	}
	task, err := model.Find[models.Task](r, taskID)
	if err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "任务不存在，或者你没有访问权限。", "")
		}
		return web.Fail(err)
	}
	workspace, err := actions.WorkspaceByID(r, task.WorkspaceID)
	if err != nil {
		return web.Fail(err)
	}
	if err := auth.Authorize(r, policies.ManageWorkspace(workspace)); err != nil {
		return api.RequestError(r, http.StatusNotFound, "任务不存在，或者你没有访问权限。", "")
	}
	current := task.Status
	active, err := model.Query[models.Run]().
		WhereEq("task_id", task.ID).
		WhereIn("status", []string{"queued", "running", "waiting"}).
		Exists(r)
	if err != nil {
		return web.Fail(err)
	}
	if active {
		return api.RequestError(r, http.StatusConflict, "任务仍在处理中，请等待 Bot 完成或使用重试操作。", "")
	}

	switch form.Status {
	case "done":
		if current == "done" {
			return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
		}
		if current == "waiting_on_me" {
			return api.RequestError(r, http.StatusConflict, "请先在“待我处理”中处理审批或问题。", "")
		}
		if err := model.Update(r, &task, db.Values{"status": "done"}); err != nil {
			return web.Fail(err)
		}
		actions.BroadcastWorkspaceChange(r, task.WorkspaceID, "tasks", "updated", task.AssigneeBotID, &task.ID)
		return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
	case "backlog":
		if current == "backlog" {
			return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
		}
		if current == "waiting_on_me" {
			return api.RequestError(r, http.StatusConflict, "请先在“待我处理”中处理审批或问题。", "")
		}
		ok, err := actions.RetryTask(r, taskID)
		if err != nil {
			return api.RequestError(r, http.StatusUnprocessableEntity, err.Error(), "")
		}
		if !ok {
			return api.RequestError(r, http.StatusServiceUnavailable, "后台任务队列尚未启用。", "")
		}
		return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
	default:
		return api.RequestError(r, http.StatusUnprocessableEntity, "任务状态无效。", "")
	}
}

func Retry(r *web.Request) *web.Response {
	ok, err := actions.RetryTask(r, r.PathValue("task"))
	if err != nil {
		if db.IsNotFound(err) {
			return api.RequestError(r, http.StatusNotFound, "任务不存在，或者你没有访问权限。", "")
		}
		if _, denied := errors.AsType[*auth.Denial](err); denied {
			return api.RequestError(r, http.StatusNotFound, "任务不存在，或者你没有访问权限。", "")
		}
		return api.RequestError(r, http.StatusUnprocessableEntity, err.Error(), "")
	}
	if !ok {
		return api.RequestError(r, http.StatusServiceUnavailable, "后台任务队列尚未启用。", "")
	}
	return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
}

func loadReports(ctx context.Context, workspaceID string, ids []string) ([]messageRow, error) {
	if len(ids) == 0 {
		return []messageRow{}, nil
	}
	return db.Table("messages").
		WhereEq("workspace_id", workspaceID).
		WhereGroup(func(q *db.Query) *db.Query {
			for index, id := range ids {
				pattern := "task-" + id + "-%"
				if index == 0 {
					q = q.WhereLike("ui_id", pattern, false)
				} else {
					q = q.OrWhereLike("ui_id", pattern, false)
				}
			}
			return q
		}).
		OrderBy("created_at").
		Limit(100).
		Get[messageRow](ctx)
}

func toDetail(row models.Task) Detail {
	return Detail{
		ID:             row.ID,
		Title:          row.Title,
		Body:           row.Body,
		Status:         row.Status,
		Source:         row.Source,
		Depth:          row.Depth,
		AssigneeBotID:  row.AssigneeBotID,
		CreatedByBotID: row.CreatedByBotID,
		ParentTaskID:   row.ParentTaskID,
		Result:         row.Result,
		CreatedAt:      row.CreatedAt,
		UpdatedAt:      row.UpdatedAt,
	}
}

func taskIDFromUIID(uiID *string, fallback string) *string {
	if uiID == nil || !strings.HasPrefix(*uiID, "task-") {
		return &fallback
	}
	trimmed := strings.TrimPrefix(*uiID, "task-")
	if len(trimmed) < 36 {
		return &fallback
	}
	id := trimmed[:36]
	if _, err := uuid.Parse(id); err != nil {
		return &fallback
	}
	return &id
}
