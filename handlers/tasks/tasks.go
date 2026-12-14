package tasks

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/db"
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/support/api"
	"app/support/backendauth"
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

type taskRow struct {
	ID             string                   `db:"id"`
	WorkspaceID    string                   `db:"workspace_id"`
	Title          string                   `db:"title"`
	Body           string                   `db:"body"`
	Status         string                   `db:"status"`
	Source         string                   `db:"source"`
	Depth          int                      `db:"depth"`
	AssigneeBotID  *string                  `db:"assignee_bot_id"`
	CreatedByBotID *string                  `db:"created_by_bot_id"`
	ParentTaskID   *string                  `db:"parent_task_id"`
	Result         *db.JSON[map[string]any] `db:"result"`
	CreatedAt      time.Time                `db:"created_at"`
	UpdatedAt      time.Time                `db:"updated_at"`
}

type activityRow struct {
	ID        string    `db:"id"`
	BotID     *string   `db:"bot_id"`
	TaskID    *string   `db:"task_id"`
	Type      string    `db:"type"`
	Summary   string    `db:"summary"`
	CreatedAt time.Time `db:"created_at"`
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
	taskID := r.PathValue("task")
	userID := backendauth.UserID(r)
	root, err := db.Select[taskRow](r, taskSelect+`
		where t.id = cast(? as uuid)
		  and exists (
		    select 1 from workspaces w
		    where w.id = t.workspace_id and w.owner_id = cast(? as uuid)
		  )`,
		taskID, userID,
	)
	if err != nil {
		return web.Fail(err)
	}
	if len(root) == 0 {
		return api.Error(http.StatusNotFound, "任务不存在，或者你没有访问权限。")
	}

	tree := []taskRow{root[0]}
	frontier := []string{root[0].ID}
	for level := 0; level < maxTreeDepth && len(frontier) > 0; level++ {
		children, err := db.Select[taskRow](r, taskSelect+`
			where t.parent_task_id in (?)
			  and exists (
			    select 1 from workspaces w
			    where w.id = t.workspace_id and w.owner_id = cast(? as uuid)
			  )`,
			db.In(frontier), userID,
		)
		if err != nil {
			return web.Fail(err)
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

	activityRows, err := db.Select[activityRow](r,
		`select id::text, bot_id::text, task_id::text, type, summary, created_at
		 from activity
		 where task_id in (?)
		 order by created_at asc
		 limit 300`,
		db.In(ids),
	)
	if err != nil {
		return web.Fail(err)
	}

	messages, err := loadReports(r, root[0].WorkspaceID, ids)
	if err != nil {
		return web.Fail(err)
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
			TaskID: taskIDFromUIID(row.UIID, root[0].ID),
			Text:   strings.Join(texts, "\n"),
		})
	}
	sort.SliceStable(thread, func(i, j int) bool {
		return thread[i].At.Before(thread[j].At)
	})

	var parent *Detail
	if root[0].ParentTaskID != nil {
		parents, err := db.Select[taskRow](r, taskSelect+`
			where t.id = cast(? as uuid)
			  and exists (
			    select 1 from workspaces w
			    where w.id = t.workspace_id and w.owner_id = cast(? as uuid)
			  )`,
			*root[0].ParentTaskID, userID,
		)
		if err != nil {
			return web.Fail(err)
		}
		if len(parents) > 0 {
			view := toDetail(parents[0])
			parent = &view
		}
	}

	subtasks := make([]Detail, 0, len(tree)-1)
	for _, task := range tree[1:] {
		subtasks = append(subtasks, toDetail(task))
	}

	return web.JSON(map[string]any{
		"ok":       true,
		"task":     toDetail(root[0]),
		"subtasks": subtasks,
		"parent":   parent,
		"thread":   thread,
	})
}

func UpdateStatus(r *web.Request) *web.Response {
	form, err := r.Validate[StatusInput]()
	if err != nil {
		return web.Fail(err)
	}
	result, err := db.Exec(r,
		`update tasks t
		 set status = cast(? as task_status)
		 where t.id = cast(? as uuid)
		   and exists (
		     select 1 from workspaces w
		     where w.id = t.workspace_id and w.owner_id = cast(? as uuid)
		   )`,
		form.Status, r.PathValue("task"), backendauth.UserID(r),
	)
	if err != nil {
		return web.Fail(err)
	}
	updated, err := result.RowsAffected()
	if err != nil {
		return web.Fail(err)
	}
	if updated == 0 {
		return api.Error(http.StatusNotFound, "任务不存在，或者你没有访问权限。")
	}
	return api.OK()
}

func Retry(r *web.Request) *web.Response {
	ok, err := actions.RetryTask(r, r.PathValue("task"))
	if err != nil {
		return api.Error(http.StatusUnprocessableEntity, err.Error())
	}
	if !ok {
		return api.Error(http.StatusServiceUnavailable, "后台任务队列尚未启用。")
	}
	return api.OK()
}

const taskSelect = `
	select t.id::text, t.workspace_id::text, t.title, t.body, t.status::text, t.source::text,
	       t.depth, t.assignee_bot_id::text, t.created_by_bot_id::text,
	       t.parent_task_id::text, t.result, t.created_at, t.updated_at
	from tasks t`

func loadReports(r *web.Request, workspaceID string, ids []string) ([]messageRow, error) {
	if len(ids) == 0 {
		return []messageRow{}, nil
	}
	conditions := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids)+1)
	args = append(args, workspaceID)
	for _, id := range ids {
		conditions = append(conditions, "ui_id like ?")
		args = append(args, "task-"+id+"-%")
	}
	query := `select id::text, bot_id::text, ui_id, parts, created_at
		from messages
		where workspace_id = cast(? as uuid) and (` + strings.Join(conditions, " or ") + `)
		order by created_at asc
		limit 100`
	return db.Select[messageRow](r, query, args...)
}

func toDetail(row taskRow) Detail {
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
