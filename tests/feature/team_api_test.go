package feature_test

import (
	"net/http"
	"testing"

	"go.laravel.com/db"
)

func TestDepartmentsAndBotsLifecycle(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "team@example.com")
	workspaceID := createWorkspace(t, client, userID, "团队办公室")
	headDepartmentID := createHeadDepartment(t, client, workspaceID, "总裁办公室")

	departmentsURI := "/api/v1/workspaces/" + workspaceID + "/departments"
	first := signed(client, userID, http.MethodPost, departmentsURI).
		PostJSON(departmentsURI, map[string]any{
			"name": "研究部", "color": "#5c8fd6", "description": "市场研究", "kind": "research",
		}).
		AssertOK().
		JSON[map[string]any]()["id"].(string)
	firstURI := departmentsURI + "/" + first
	signed(client, userID, http.MethodPatch, firstURI).
		PatchJSON(firstURI, map[string]any{
			"name": "研究一区", "color": "#123456", "description": "更新说明", "kind": "research",
		}).AssertOK()

	second := signed(client, userID, http.MethodPost, departmentsURI).
		PostJSON(departmentsURI, map[string]any{
			"name": "工程部", "color": "#abcdef", "description": "工程研发", "kind": "engineering",
		}).
		JSON[map[string]any]()["id"].(string)

	floor := func(id string) int {
		value, err := db.SelectOne[int](client.Context(),
			`select floor_index from departments where id = cast(? as uuid)`, id)
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	if floor(headDepartmentID) <= floor(second) || floor(second) <= floor(first) {
		t.Fatalf("unexpected floor order: head=%d first=%d second=%d", floor(headDepartmentID), floor(first), floor(second))
	}

	orderURI := departmentsURI + "/order"
	signed(client, userID, http.MethodPost, orderURI).
		PostJSON(orderURI, map[string]any{"bottomUp": []string{second, first}}).
		AssertOK()
	if floor(second) >= floor(first) {
		t.Fatalf("floors were not reordered: first=%d second=%d", floor(first), floor(second))
	}

	botsURI := "/api/v1/workspaces/" + workspaceID + "/bots"
	botID := signed(client, userID, http.MethodPost, botsURI).
		PostJSON(botsURI, map[string]any{
			"name": "研究员", "departmentId": first, "role": "worker",
			"shape": "sphere", "color": "#5c8fd6", "instructions": "研究市场",
			"tools": []string{"web.search"}, "apps": []string{"*"}, "model": "deepseek-chat",
		}).
		AssertOK().
		JSON[map[string]any]()["id"].(string)

	botURI := botsURI + "/" + botID
	signed(client, userID, http.MethodPatch, botURI).
		PatchJSON(botURI, map[string]any{
			"name": "高级研究员", "departmentId": first, "role": "worker",
			"shape": "cube", "color": "#abcdef", "instructions": "深入研究",
			"tools": []string{"web.search"}, "apps": []string{"*"}, "model": "deepseek-reasoner",
		}).AssertOK()

	deleteFirstURI := departmentsURI + "/" + first
	signed(client, userID, http.MethodDelete, deleteFirstURI).
		DeleteJSON(deleteFirstURI, map[string]any{"moveBotsTo": second}).
		AssertOK()
	moved, err := db.SelectOne[string](client.Context(),
		`select department_id::text from bots where id = cast(? as uuid)`, botID)
	if err != nil || moved != second {
		t.Fatalf("bot department = %q, want %q (err=%v)", moved, second, err)
	}

	signed(client, userID, http.MethodDelete, botURI).DeleteJSON(botURI, nil).AssertOK()
}

func TestTeamEndpointsRejectOtherWorkspaces(t *testing.T) {
	client := newBackendClient(t)
	ownerID := createUser(t, client, "team-owner@example.com")
	otherID := createUser(t, client, "team-other@example.com")
	workspaceID := createWorkspace(t, client, ownerID, "团队隔离")
	headDepartmentID := createHeadDepartment(t, client, workspaceID, "总裁办公室")

	uri := "/api/v1/workspaces/" + workspaceID + "/departments/" + headDepartmentID
	signed(client, otherID, http.MethodPatch, uri).
		PatchJSON(uri, map[string]any{
			"name": "越权", "color": "#000000", "description": "", "kind": "custom",
		}).
		AssertNotFound()

	botsURI := "/api/v1/workspaces/" + workspaceID + "/bots"
	signed(client, otherID, http.MethodPost, botsURI).
		PostJSON(botsURI, map[string]any{
			"name": "越权 Bot", "departmentId": headDepartmentID, "role": "worker",
			"shape": "sphere", "color": "#000000", "instructions": "",
			"tools": []string{}, "apps": []string{}, "model": "deepseek-chat",
		}).
		AssertNotFound()
}
