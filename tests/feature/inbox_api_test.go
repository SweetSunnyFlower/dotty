package feature_test

import (
	"net/http"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
)

type inboxSnapshot struct {
	Status        string         `json:"status"`
	EditedPayload map[string]any `json:"edited_payload"`
}

func TestApprovalCanEditOnlyExistingStringArguments(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "approval@example.com")
	workspaceID := createWorkspace(t, client, userID, "审批办公室")
	departmentID := createDepartment(t, client, workspaceID, "助理部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "助理")
	itemID := createInboxItem(t, client, workspaceID, botID, "approval", "send",
		`{"text":"发送邮件"}`,
		"")
	if _, err := db.Exec(client.Context(),
		`update inbox_items
		 set input = cast(? as jsonb)
		 where id = cast(? as uuid)`,
		`{"tools":[{"tool":"send_email","arguments":{"to":"old@example.com","subject":"旧标题","send_now":false}}]}`,
		itemID,
	); err != nil {
		t.Fatal(err)
	}

	uri := "/api/v1/inbox/" + itemID + "/approval"
	signed(client, userID, http.MethodPost, uri).PostJSON(uri, map[string]any{
		"decision": "approve",
		"edits": []map[string]string{{
			"to":       "new@example.com",
			"subject":  "新标题",
			"send_now": "yes",
		}},
	}).AssertOK()

	row := loadInboxSnapshot(t, client, itemID)
	if row.Status != "approved" {
		t.Fatalf("status = %q, want approved", row.Status)
	}
	tools, _ := row.EditedPayload["tools"].([]any)
	tool, _ := tools[0].(map[string]any)
	args, _ := tool["arguments"].(map[string]any)
	if args["to"] != "new@example.com" || args["subject"] != "新标题" {
		t.Fatalf("edits were not applied: %#v", args)
	}
	if args["send_now"] != false {
		t.Fatalf("non-string argument was modified: %#v", args["send_now"])
	}

	signed(client, userID, http.MethodPost, uri).
		PostJSON(uri, map[string]any{"decision": "approve"}).
		AssertStatus(http.StatusConflict)
}

func TestInboxDecisionsRespectKindOwnershipAndExpiry(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "inbox-owner@example.com")
	otherID := createUser(t, client, "inbox-other@example.com")
	workspaceID := createWorkspace(t, client, userID, "收件箱办公室")
	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")

	questionID := createInboxItem(t, client, workspaceID, botID, "question", "", `{"text":"要继续吗？"}`, "")
	questionURI := "/api/v1/inbox/" + questionID + "/answer"
	signed(client, userID, http.MethodPost, questionURI).
		PostJSON(questionURI, map[string]any{"answer": "继续"}).
		AssertOK()
	if row := loadInboxSnapshot(t, client, questionID); row.Status != "answered" {
		t.Fatalf("question status = %q, want answered", row.Status)
	}

	skipID := createInboxItem(t, client, workspaceID, botID, "question", "", `{"text":"要跳过吗？"}`, "")
	skipURI := "/api/v1/inbox/" + skipID + "/skip"
	signed(client, userID, http.MethodPost, skipURI).PostJSON(skipURI, nil).AssertOK()
	if row := loadInboxSnapshot(t, client, skipID); row.Status != "rejected" {
		t.Fatalf("skipped question status = %q, want rejected", row.Status)
	}

	rejectID := createInboxItem(t, client, workspaceID, botID, "approval", "send", `{"text":"发送邮件"}`, "")
	rejectURI := "/api/v1/inbox/" + rejectID + "/approval"
	signed(client, userID, http.MethodPost, rejectURI).
		PostJSON(rejectURI, map[string]any{"decision": "reject", "note": "收件人不正确"}).
		AssertOK()
	if row := loadInboxSnapshot(t, client, rejectID); row.Status != "rejected" {
		t.Fatalf("rejected approval status = %q, want rejected", row.Status)
	}

	expiredID := createInboxItem(t, client, workspaceID, botID, "approval", "send", `{"text":"过期事项"}`, "73 hours")
	expiredURI := "/api/v1/inbox/" + expiredID + "/approval"
	signed(client, userID, http.MethodPost, expiredURI).
		PostJSON(expiredURI, map[string]any{"decision": "approve"}).
		AssertStatus(http.StatusGone)

	crossURI := "/api/v1/inbox/" + questionID + "/skip"
	signed(client, otherID, http.MethodPost, crossURI).PostJSON(crossURI, nil).AssertNotFound()
}

func createInboxItem(
	t *testing.T,
	client *laraveltest.Client,
	workspaceID, botID, kind, action, preview, age string,
) string {
	t.Helper()
	ctx := client.Context()
	query := `insert into inbox_items (workspace_id, bot_id, kind, action, title, preview`
	args := []any{workspaceID, botID, kind, nullableString(action), "待处理事项", preview}
	if action == "" {
		query = `insert into inbox_items (workspace_id, bot_id, kind, title, preview`
		args = []any{workspaceID, botID, kind, "待处理事项", preview}
	}
	query += `, created_at) values (cast(? as uuid), cast(? as uuid), ?`
	if action != "" {
		query += `, ?::inbox_action`
	}
	query += `, ?, cast(? as jsonb),`
	if age != "" {
		query += ` now() - cast(? as interval)) returning id::text`
		args = append(args, age)
	} else {
		query += ` now()) returning id::text`
	}
	id, err := db.SelectOne[string](ctx, query, args...)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func loadInboxSnapshot(t *testing.T, client *laraveltest.Client, itemID string) inboxSnapshot {
	t.Helper()
	row, err := db.SelectOne[struct {
		Status        string                   `db:"status"`
		EditedPayload *db.JSON[map[string]any] `db:"edited_payload"`
	}](client.Context(),
		`select status::text, edited_payload from inbox_items where id = cast(? as uuid)`,
		itemID,
	)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := inboxSnapshot{Status: row.Status}
	if row.EditedPayload != nil {
		snapshot.EditedPayload = row.EditedPayload.V
	}
	return snapshot
}
