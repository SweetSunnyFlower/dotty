package actions

import (
	"context"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/policies"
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

func TaskDetail(ctx context.Context, taskID string) (map[string]any, error) {
	if _, err := uuid.Parse(taskID); err != nil {
		return nil, &db.NotFoundError{Table: "tasks"}
	}
	root, err := model.Find[models.Task](ctx, taskID)
	if err != nil {
		return nil, err
	}
	workspace, err := WorkspaceByID(ctx, root.WorkspaceID)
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

	messages, err := loadTaskReports(ctx, root.WorkspaceID, ids)
	if err != nil {
		return nil, err
	}

	thread := make([]ThreadItem, 0, len(activityRows)+len(messages))
	for _, row := range activityRows {
		thread = append(thread, ThreadItem{
			Kind: "activity", ID: row.ID, At: row.CreatedAt, BotID: row.BotID,
			TaskID: row.TaskID, Type: row.Type, Text: row.Summary,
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
			Kind: "report", ID: row.ID, At: row.CreatedAt, BotID: &botID,
			TaskID: taskIDFromUIID(row.UIID, root.ID), Text: strings.Join(texts, "\n"),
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
		"ok": true, "task": toDetail(root), "subtasks": subtasks,
		"parent": parent, "thread": thread,
	}, nil
}

func loadTaskReports(ctx context.Context, workspaceID string, ids []string) ([]messageRow, error) {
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
		ID: row.ID, Title: row.Title, Body: row.Body, Status: row.Status,
		Source: row.Source, Depth: row.Depth, AssigneeBotID: row.AssigneeBotID,
		CreatedByBotID: row.CreatedByBotID, ParentTaskID: row.ParentTaskID,
		Result: row.Result, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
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
