package office

import (
	"context"
	"math"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/web"

	"app/support/api"
	"app/support/backendauth"
)

var (
	hexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	shapes   = map[string]bool{
		"sphere":   true,
		"cube":     true,
		"capsule":  true,
		"cylinder": true,
		"cone":     true,
		"diamond":  true,
	}
)

type Workspace struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Icon        string `json:"icon"`
	OwnerHandle string `json:"ownerHandle"`
}

type Department struct {
	ID          string  `json:"id"`
	Name        string  `json:"name"`
	Kind        string  `json:"kind"`
	FloorIndex  int     `json:"floorIndex"`
	Color       *string `json:"color"`
	Description string  `json:"description"`
}

type Avatar struct {
	Shape string `json:"shape"`
	Color string `json:"color"`
}

type Bot struct {
	ID           string   `json:"id"`
	DepartmentID string   `json:"departmentId"`
	Role         string   `json:"role"`
	Name         string   `json:"name"`
	Status       string   `json:"status"`
	StatusDetail string   `json:"statusDetail"`
	LastActive   string   `json:"lastActive"`
	Avatar       Avatar   `json:"avatar"`
	Tools        []string `json:"tools"`
	Apps         []string `json:"apps"`
	Instructions string   `json:"instructions"`
	Model        *string  `json:"model,omitempty"`
}

type InboxItem struct {
	ID      string  `json:"id"`
	BotID   string  `json:"botId"`
	Kind    string  `json:"kind"`
	Action  *string `json:"action,omitempty"`
	Title   string  `json:"title"`
	Preview string  `json:"preview"`
	TaskID  *string `json:"taskId,omitempty"`
	Calls   any     `json:"calls,omitempty"`
	Access  any     `json:"access,omitempty"`
	PR      any     `json:"pr,omitempty"`
	Ago     string  `json:"ago,omitempty"`
}

type FinishedItem struct {
	ID      string `json:"id"`
	BotID   string `json:"botId"`
	Summary string `json:"summary"`
	Ago     string `json:"ago"`
}

type RoutineLastRun struct {
	TaskID string `json:"taskId"`
	Status string `json:"status"`
	Ago    string `json:"ago"`
}

type Routine struct {
	ID        string          `json:"id"`
	BotID     string          `json:"botId"`
	Name      string          `json:"name"`
	Schedule  string          `json:"schedule"`
	NextRunIn string          `json:"nextRunIn"`
	Enabled   bool            `json:"enabled"`
	Cron      string          `json:"cron"`
	Timezone  string          `json:"timezone"`
	Prompt    string          `json:"prompt"`
	LastRun   *RoutineLastRun `json:"lastRun,omitempty"`
}

type ActivityEntry struct {
	ID     string  `json:"id"`
	Time   string  `json:"time"`
	BotID  string  `json:"botId"`
	Text   string  `json:"text"`
	Type   string  `json:"type,omitempty"`
	TaskID *string `json:"taskId,omitempty"`
}

type TaskCode struct {
	Repo     string  `json:"repo"`
	Status   string  `json:"status"`
	PRNumber *int    `json:"prNumber,omitempty"`
	PRURL    *string `json:"prUrl,omitempty"`
	Tests    *string `json:"tests,omitempty"`
	PRState  *string `json:"prState,omitempty"`
}

type Task struct {
	ID               string    `json:"id"`
	Title            string    `json:"title"`
	Status           string    `json:"status"`
	AssigneeBotID    string    `json:"assigneeBotId"`
	Source           string    `json:"source"`
	DelegatedByBotID *string   `json:"delegatedByBotId,omitempty"`
	Updated          string    `json:"updated"`
	Result           string    `json:"result,omitempty"`
	RoutineID        *string   `json:"routineId,omitempty"`
	Code             *TaskCode `json:"code,omitempty"`
}

type Snapshot struct {
	Workspace   Workspace       `json:"workspace"`
	Workspaces  []Workspace     `json:"workspaces"`
	Departments []Department    `json:"departments"`
	Bots        []Bot           `json:"bots"`
	Inbox       []InboxItem     `json:"inbox"`
	Finished    []FinishedItem  `json:"finished"`
	Routines    []Routine       `json:"routines"`
	Activity    []ActivityEntry `json:"activity"`
	Tasks       []Task          `json:"tasks"`
	TimeZone    string          `json:"timeZone,omitempty"`
}

type workspaceRow struct {
	ID        string    `db:"id"`
	Name      string    `db:"name"`
	Icon      string    `db:"icon"`
	CreatedAt time.Time `db:"created_at"`
}

type departmentRow struct {
	ID          string  `db:"id"`
	Name        string  `db:"name"`
	Kind        string  `db:"kind"`
	FloorIndex  int     `db:"floor_index"`
	Color       *string `db:"color"`
	Description string  `db:"description"`
}

type avatarPayload struct {
	Shape string `json:"shape"`
	Color string `json:"color"`
}

type botRow struct {
	ID           string                 `db:"id"`
	DepartmentID string                 `db:"department_id"`
	Role         string                 `db:"role"`
	Name         string                 `db:"name"`
	Instructions string                 `db:"instructions"`
	ToolKeys     []string               `db:"tool_keys"`
	AppKeys      []string               `db:"app_keys"`
	Avatar       db.JSON[avatarPayload] `db:"avatar"`
	Model        *string                `db:"model"`
	Status       string                 `db:"status"`
	StatusDetail string                 `db:"status_detail"`
	LastActiveAt *time.Time             `db:"last_active_at"`
	CreatedAt    time.Time              `db:"created_at"`
}

type inboxRow struct {
	ID        string                  `db:"id"`
	BotID     *string                 `db:"bot_id"`
	TaskID    *string                 `db:"task_id"`
	Kind      string                  `db:"kind"`
	Action    *string                 `db:"action"`
	Title     string                  `db:"title"`
	Preview   db.JSON[map[string]any] `db:"preview"`
	CreatedAt time.Time               `db:"created_at"`
}

type taskRow struct {
	ID             string                   `db:"id"`
	Title          string                   `db:"title"`
	Status         string                   `db:"status"`
	AssigneeBotID  *string                  `db:"assignee_bot_id"`
	CreatedByBotID *string                  `db:"created_by_bot_id"`
	Source         string                   `db:"source"`
	UpdatedAt      time.Time                `db:"updated_at"`
	Result         *db.JSON[map[string]any] `db:"result"`
	RoutineID      *string                  `db:"routine_id"`
}

type routineRow struct {
	ID        string     `db:"id"`
	BotID     string     `db:"bot_id"`
	Name      string     `db:"name"`
	Cron      string     `db:"cron"`
	Timezone  string     `db:"timezone"`
	Prompt    string     `db:"prompt"`
	Enabled   bool       `db:"enabled"`
	NextRunAt *time.Time `db:"next_run_at"`
	CreatedAt time.Time  `db:"created_at"`
}

type activityRow struct {
	ID        string    `db:"id"`
	BotID     *string   `db:"bot_id"`
	TaskID    *string   `db:"task_id"`
	Type      string    `db:"type"`
	Summary   string    `db:"summary"`
	CreatedAt time.Time `db:"created_at"`
}

type codeRunRow struct {
	TaskID   *string `db:"task_id"`
	Repo     string  `db:"repo"`
	Status   string  `db:"status"`
	PRNumber *int    `db:"pr_number"`
	PRURL    *string `db:"pr_url"`
	Tests    *string `db:"tests"`
	PRState  *string `db:"pr_state"`
}

func Index(r *web.Request) *web.Response {
	userID := backendauth.UserID(r)
	rows, err := db.Select[workspaceRow](r,
		`select id::text, name, icon, created_at
		 from workspaces
		 where owner_id = cast(? as uuid)
		 order by created_at asc`,
		userID,
	)
	if err != nil {
		return web.Fail(err)
	}
	handle := ownerHandle(r, userID)
	workspaces := make([]Workspace, 0, len(rows))
	for _, row := range rows {
		workspaces = append(workspaces, Workspace{
			ID:          row.ID,
			Name:        row.Name,
			Icon:        row.Icon,
			OwnerHandle: handle,
		})
	}
	return web.JSON(workspaces)
}

func Show(r *web.Request) *web.Response {
	userID := backendauth.UserID(r)
	workspaceID := r.PathValue("workspace")
	if userID == "" {
		return api.Error(http.StatusUnauthorized, "请先登录。")
	}
	if _, err := uuid.Parse(workspaceID); err != nil {
		return api.Error(http.StatusNotFound, "未找到办公室")
	}

	workspaces, err := db.Select[workspaceRow](r,
		`select id::text, name, icon, created_at
		 from workspaces
		 where owner_id = cast(? as uuid)
		 order by created_at asc`,
		userID,
	)
	if err != nil {
		return web.Fail(err)
	}

	var current *workspaceRow
	for i := range workspaces {
		if workspaces[i].ID == workspaceID {
			current = &workspaces[i]
			break
		}
	}
	if current == nil {
		return api.Error(http.StatusNotFound, "未找到办公室")
	}

	handle := ownerHandle(r, userID)
	workspaceViews := make([]Workspace, 0, len(workspaces))
	for _, workspace := range workspaces {
		workspaceViews = append(workspaceViews, Workspace{
			ID:          workspace.ID,
			Name:        workspace.Name,
			Icon:        workspace.Icon,
			OwnerHandle: handle,
		})
	}

	departments, err := loadDepartments(r, workspaceID)
	if err != nil {
		return web.Fail(err)
	}
	bots, err := loadBots(r, workspaceID)
	if err != nil {
		return web.Fail(err)
	}
	inboxRows, err := db.Select[inboxRow](r,
		`select id::text, bot_id::text, task_id::text, kind::text, action::text, title, preview, created_at
		 from inbox_items
		 where workspace_id = cast(? as uuid) and status = 'pending'
		 order by created_at desc`,
		workspaceID,
	)
	if err != nil {
		return web.Fail(err)
	}
	taskRows, err := db.Select[taskRow](r,
		`select id::text, title, status::text, assignee_bot_id::text, created_by_bot_id::text,
		        source::text, updated_at, result, routine_id::text
		 from tasks
		 where workspace_id = cast(? as uuid)
		   and status in ('backlog', 'doing', 'waiting_on_me', 'done', 'failed')
		 order by position asc, updated_at desc
		 limit 200`,
		workspaceID,
	)
	if err != nil {
		return web.Fail(err)
	}
	routineRows, err := db.Select[routineRow](r,
		`select id::text, bot_id::text, name, cron, timezone, prompt, enabled, next_run_at, created_at
		 from routines
		 where workspace_id = cast(? as uuid)
		 order by created_at asc`,
		workspaceID,
	)
	if err != nil {
		return web.Fail(err)
	}
	activityRows, err := db.Select[activityRow](r,
		`select id::text, bot_id::text, task_id::text, type, summary, created_at
		 from activity
		 where workspace_id = cast(? as uuid)
		 order by created_at desc
		 limit 40`,
		workspaceID,
	)
	if err != nil {
		return web.Fail(err)
	}
	codeRows, err := db.Select[codeRunRow](r,
		`select task_id::text, repo, status::text, pr_number, pr_url, tests, pr_state
		 from code_runs
		 where workspace_id = cast(? as uuid) and task_id is not null
		 order by created_at desc
		 limit 200`,
		workspaceID,
	)
	if err != nil {
		return web.Fail(err)
	}

	timeZone := "UTC"
	timezones, err := db.Select[string](r,
		`select timezone from profiles where user_id = cast(? as uuid)`,
		userID,
	)
	if err != nil {
		return web.Fail(err)
	}
	if len(timezones) > 0 && timezones[0] != "" {
		timeZone = timezones[0]
	}

	now := date.Now(r)
	codeByTask := map[string]TaskCode{}
	for _, code := range codeRows {
		if code.TaskID == nil {
			continue
		}
		if _, exists := codeByTask[*code.TaskID]; exists {
			continue
		}
		codeByTask[*code.TaskID] = TaskCode{
			Repo:     code.Repo,
			Status:   code.Status,
			PRNumber: code.PRNumber,
			PRURL:    code.PRURL,
			Tests:    code.Tests,
			PRState:  code.PRState,
		}
	}

	tasks := make([]Task, 0, len(taskRows))
	for _, row := range taskRows {
		if row.AssigneeBotID == nil {
			continue
		}
		view := Task{
			ID:               row.ID,
			Title:            row.Title,
			Status:           row.Status,
			AssigneeBotID:    *row.AssigneeBotID,
			Source:           row.Source,
			DelegatedByBotID: row.CreatedByBotID,
			Updated:          ago(row.UpdatedAt, now),
			Result:           resultText(row.Result),
			RoutineID:        row.RoutineID,
		}
		if code, ok := codeByTask[row.ID]; ok {
			view.Code = &code
		}
		tasks = append(tasks, view)
	}

	inbox := make([]InboxItem, 0, len(inboxRows))
	for _, row := range inboxRows {
		if row.BotID == nil {
			continue
		}
		item := InboxItem{
			ID:      row.ID,
			BotID:   *row.BotID,
			Kind:    row.Kind,
			Action:  row.Action,
			Title:   row.Title,
			Preview: previewText(row.Preview.V),
			TaskID:  row.TaskID,
			Ago:     ago(row.CreatedAt, now),
		}
		if calls, ok := row.Preview.V["calls"]; ok {
			item.Calls = calls
		}
		if row.Kind == "access" {
			item.Access = row.Preview.V
		}
		if row.Action != nil && *row.Action == "merge" {
			item.PR = row.Preview.V["pr"]
		}
		inbox = append(inbox, item)
	}

	routines := make([]Routine, 0, len(routineRows))
	for _, row := range routineRows {
		view := Routine{
			ID:        row.ID,
			BotID:     row.BotID,
			Name:      row.Name,
			Schedule:  describeCron(row.Cron),
			NextRunIn: "已暂停",
			Enabled:   row.Enabled,
			Cron:      row.Cron,
			Timezone:  row.Timezone,
			Prompt:    row.Prompt,
		}
		if row.Enabled && row.NextRunAt != nil {
			view.NextRunIn = until(*row.NextRunAt, now) + "后"
		}
		var latest *taskRow
		for i := range taskRows {
			task := &taskRows[i]
			if task.RoutineID == nil || *task.RoutineID != row.ID {
				continue
			}
			if latest == nil || task.UpdatedAt.After(latest.UpdatedAt) {
				latest = task
			}
		}
		if latest != nil {
			view.LastRun = &RoutineLastRun{
				TaskID: latest.ID,
				Status: latest.Status,
				Ago:    ago(latest.UpdatedAt, now),
			}
		}
		routines = append(routines, view)
	}

	location, locationErr := time.LoadLocation(timeZone)
	if locationErr != nil {
		location = time.UTC
	}
	activity := make([]ActivityEntry, 0, len(activityRows))
	for _, row := range activityRows {
		if row.BotID == nil {
			continue
		}
		activity = append(activity, ActivityEntry{
			ID:     row.ID,
			Time:   row.CreatedAt.In(location).Format("15:04"),
			BotID:  *row.BotID,
			Text:   row.Summary,
			Type:   row.Type,
			TaskID: row.TaskID,
		})
	}

	finished := make([]FinishedItem, 0, 6)
	for _, task := range tasks {
		if task.Status != "done" {
			continue
		}
		agoText := task.Updated + "前"
		if task.Updated == "刚刚" {
			agoText = task.Updated
		}
		finished = append(finished, FinishedItem{
			ID:      task.ID,
			BotID:   task.AssigneeBotID,
			Summary: task.Title,
			Ago:     agoText,
		})
		if len(finished) == 6 {
			break
		}
	}

	return web.JSON(Snapshot{
		Workspace:   workspaceViews[indexOfWorkspace(workspaces, workspaceID)],
		Workspaces:  workspaceViews,
		Departments: departments,
		Bots:        bots,
		Inbox:       inbox,
		Finished:    finished,
		Routines:    routines,
		Activity:    activity,
		Tasks:       tasks,
		TimeZone:    timeZone,
	})
}

func ownerHandle(ctx context.Context, userID string) string {
	emails, err := db.Select[string](ctx,
		`select email from "user" where id = cast(? as uuid)`,
		userID,
	)
	if err != nil || len(emails) == 0 || emails[0] == "" {
		return "@you"
	}
	prefix, _, _ := strings.Cut(emails[0], "@")
	if prefix == "" {
		return "@you"
	}
	return "@" + prefix
}

func loadDepartments(ctx context.Context, workspaceID string) ([]Department, error) {
	rows, err := db.Select[departmentRow](ctx,
		`select id::text, name, kind::text, floor_index, color, description
		 from departments
		 where workspace_id = cast(? as uuid)`,
		workspaceID,
	)
	if err != nil {
		return nil, err
	}
	departments := make([]Department, 0, len(rows))
	for _, row := range rows {
		departments = append(departments, Department{
			ID:          row.ID,
			Name:        row.Name,
			Kind:        row.Kind,
			FloorIndex:  row.FloorIndex,
			Color:       row.Color,
			Description: row.Description,
		})
	}
	return departments, nil
}

func loadBots(ctx context.Context, workspaceID string) ([]Bot, error) {
	rows, err := db.Select[botRow](ctx,
		`select id::text, department_id::text, role::text, name, instructions,
		        tool_keys, app_keys, avatar, model, status::text, status_detail,
		        last_active_at, created_at
		 from bots
		 where workspace_id = cast(? as uuid)
		 order by created_at asc`,
		workspaceID,
	)
	if err != nil {
		return nil, err
	}
	now := date.Now(ctx)
	bots := make([]Bot, 0, len(rows))
	for _, row := range rows {
		lastActive := "—"
		if row.LastActiveAt != nil {
			lastActive = ago(*row.LastActiveAt, now)
		}
		avatar := Avatar{Shape: "sphere", Color: "#5c8fd6"}
		if shapes[row.Avatar.V.Shape] {
			avatar.Shape = row.Avatar.V.Shape
		}
		if hexColor.MatchString(row.Avatar.V.Color) {
			avatar.Color = row.Avatar.V.Color
		}
		bots = append(bots, Bot{
			ID:           row.ID,
			DepartmentID: row.DepartmentID,
			Role:         row.Role,
			Name:         row.Name,
			Status:       row.Status,
			StatusDetail: row.StatusDetail,
			LastActive:   lastActive,
			Avatar:       avatar,
			Tools:        nonNilStrings(row.ToolKeys),
			Apps:         nonNilStrings(row.AppKeys),
			Instructions: row.Instructions,
			Model:        row.Model,
		})
	}
	return bots, nil
}

func previewText(preview map[string]any) string {
	text, _ := preview["text"].(string)
	return text
}

func resultText(result *db.JSON[map[string]any]) string {
	if result == nil {
		return ""
	}
	text, _ := result.V["error"].(string)
	if text == "" {
		text, _ = result.V["summary"].(string)
	}
	text = strings.ReplaceAll(text, "**", "")
	runes := []rune(text)
	if len(runes) > 280 {
		text = string(runes[:280])
	}
	return text
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

func ago(at, now time.Time) string {
	minutes := int(math.Round(now.Sub(at).Minutes()))
	if minutes < 0 {
		minutes = 0
	}
	if minutes < 1 {
		return "刚刚"
	}
	if minutes < 60 {
		return strconv.Itoa(minutes) + " 分钟"
	}
	hours := int(math.Round(float64(minutes) / 60))
	if hours < 24 {
		return strconv.Itoa(hours) + " 小时"
	}
	return strconv.Itoa(int(math.Round(float64(hours)/24))) + " 天"
}

func until(at, now time.Time) string {
	minutes := int(math.Round(at.Sub(now).Minutes()))
	if minutes < 0 {
		minutes = 0
	}
	if minutes < 60 {
		return strconv.Itoa(minutes) + " 分钟"
	}
	hours := minutes / 60
	return strconv.Itoa(hours) + " 小时 " + strconv.Itoa(minutes%60) + " 分钟"
}

func describeCron(raw string) string {
	cron := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	parts := strings.Fields(cron)
	dayNames := []string{"星期日", "星期一", "星期二", "星期三", "星期四", "星期五", "星期六"}
	if len(parts) == 5 {
		minute, minuteErr := strconv.Atoi(parts[0])
		hour, hourErr := strconv.Atoi(parts[1])
		if minuteErr == nil && hourErr == nil && minute >= 0 && minute < 60 && hour >= 0 && hour < 24 &&
			parts[2] == "*" && parts[3] == "*" {
			clock := twoDigits(hour) + ":" + twoDigits(minute)
			switch parts[4] {
			case "*":
				return "每天 · " + clock
			case "1-5":
				return "工作日 · " + clock
			default:
				if day, err := strconv.Atoi(parts[4]); err == nil && day >= 0 && day <= 6 {
					return dayNames[day] + " · " + clock
				}
			}
		}
		if parts[0] == "0" && parts[1] == "*" && parts[2] == "*" && parts[3] == "*" && parts[4] == "*" {
			return "每小时"
		}
		if parts[0] == "0" && strings.HasPrefix(parts[1], "*/") &&
			parts[2] == "*" && parts[3] == "*" && parts[4] == "*" {
			step, err := strconv.Atoi(strings.TrimPrefix(parts[1], "*/"))
			if err == nil && map[int]bool{1: true, 2: true, 3: true, 4: true, 6: true, 8: true, 12: true}[step] {
				if step == 1 {
					return "每小时"
				}
				return "每 " + strconv.Itoa(step) + " 小时"
			}
		}
	}
	if cron == "* * * * *" {
		return "每分钟"
	}
	return "cron " + raw
}

func twoDigits(value int) string {
	if value < 10 {
		return "0" + strconv.Itoa(value)
	}
	return strconv.Itoa(value)
}

func indexOfWorkspace(rows []workspaceRow, id string) int {
	for i := range rows {
		if rows[i].ID == id {
			return i
		}
	}
	return 0
}
