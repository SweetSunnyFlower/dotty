package feature_test

import (
	"net/http"
	"net/url"
	"testing"

	"go.laravel.com/date"
	"go.laravel.com/db"

	"app/models"
)

func TestWorkspacePagesRenderFromDomainQueries(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "pages@example.com")
	workspaceID := createWorkspace(t, client, userID, "页面办公室")
	verifiedAt := date.Now(client.Context())
	user := models.User{ID: userID, Name: "Pages", Email: "pages@example.com", EmailVerifiedAt: &verifiedAt}

	client.ActingAs(&user).Get("/workspace").AssertRedirect("/workspace/" + workspaceID)
	client.ActingAs(&user).
		Get("/workspace/new").
		AssertOK().
		AssertInertia("Workspace/New").
		AssertProp("firstTime", false).
		AssertProp("cancelHref", "/workspace/"+workspaceID)
	client.ActingAs(&user).
		Get("/workspace/"+workspaceID).
		AssertOK().
		AssertInertia("Office").
		AssertProp("snapshot.workspace.id", workspaceID).
		AssertProp("snapshot.workspace.name", "页面办公室").
		AssertProp("snapshot.workspace.season", "summer").
		AssertProp("auth.user.email", "pages@example.com")

	client.ActingAs(&user).
		Get("/workspace/"+workspaceID+"?settings=github").
		AssertOK().
		AssertInertia("Office").
		AssertProp("workspaceSettings.name", "页面办公室").
		AssertProp("workspaceSettings.season", "summer").
		AssertProp("channels.stateReady", true)

	departmentID := createDepartment(t, client, workspaceID, "研究部", 1)
	botID := createBot(t, client, workspaceID, departmentID, "研究员")
	taskID := createTask(t, client, workspaceID, botID, "查看报告", "done", "")
	client.ActingAs(&user).
		Get("/workspace/"+workspaceID+"?bot="+botID+"&task="+taskID).
		AssertOK().
		AssertInertia("Office").
		AssertProp("thread.botId", botID).
		AssertProp("taskDetail.task.id", taskID)
	client.ActingAs(&user).Get("/api/browser/v1/workspaces").AssertNotFound()
}

func TestOfficeFormsSubmitThroughInertia(t *testing.T) {
	client := newBackendClient(t)
	userID := createUser(t, client, "forms@example.com")
	workspaceID := createWorkspace(t, client, userID, "表单办公室")
	createHeadDepartment(t, client, workspaceID, "总控办公室")
	verifiedAt := date.Now(client.Context())
	user := models.User{ID: userID, Name: "Forms", Email: "forms@example.com", EmailVerifiedAt: &verifiedAt}
	officeURL := "/workspace/" + workspaceID

	response := client.WithoutRedirects().ActingAs(&user).
		WithHeader("X-Inertia", "true").
		WithHeader("Referer", officeURL).
		Post(officeURL+"/departments", url.Values{
			"name": {"表单研究部"}, "color": {"#5c8fd6"}, "description": {"Inertia 提交"}, "kind": {"research"},
		})
	response.AssertStatus(http.StatusFound).AssertRedirect(officeURL)
	count, err := db.SelectOne[int](client.Context(),
		`select count(*)::int from departments where workspace_id = cast(? as uuid) and name = ?`,
		workspaceID, "表单研究部")
	if err != nil || count != 1 {
		t.Fatalf("created department count = %d, err = %v", count, err)
	}

	client.WithoutRedirects().ActingAs(&user).
		WithHeader("X-Inertia", "true").
		WithHeader("Referer", officeURL).
		Post(officeURL+"/departments", url.Values{"name": {""}}).
		AssertRedirect(officeURL)

	client.WithoutRedirects().ActingAs(&user).
		WithHeader("X-Inertia", "true").
		WithHeader("Referer", officeURL+"?settings=workspace").
		Patch(officeURL+"/settings", url.Values{
			"name":                {"表单办公室"},
			"icon":                {"🏢"},
			"season":              {"autumn"},
			"dailySpendCap":       {"12.50"},
			"dailyEngineeringCap": {"20.00"},
			"dailyTaskCap":        {"80"},
			"timezone":            {"Asia/Shanghai"},
		}).
		AssertRedirect(officeURL + "?settings=workspace")
	var spendCap, engineeringCap int
	var season string
	if err := db.From(client.Context()).QueryRowContext(client.Context(),
		`select season, daily_spend_cap_cents, daily_engineering_cap_cents
		 from workspaces where id = cast($1 as uuid)`, workspaceID,
	).Scan(&season, &spendCap, &engineeringCap); err != nil {
		t.Fatal(err)
	}
	if season != "autumn" || spendCap != 1250 || engineeringCap != 2000 {
		t.Fatalf("workspace form settings = %q %d/%d", season, spendCap, engineeringCap)
	}
}
