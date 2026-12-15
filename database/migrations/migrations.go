package migrations

import (
	"go.laravel.com/db"
	"go.laravel.com/schema"
)

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000002_create_jobs_table", Run: createJobsTable},
	{Name: "0001_01_01_000003_create_workspaces_table", Run: createWorkspacesTable},
	{Name: "0001_01_01_000004_create_departments_table", Run: createDepartmentsTable},
	{Name: "0001_01_01_000005_create_bots_table", Run: createBotsTable},
	{Name: "0001_01_01_000006_create_routines_table", Run: createRoutinesTable},
	{Name: "0001_01_01_000007_create_tasks_table", Run: createTasksTable},
	{Name: "0001_01_01_000008_create_runs_table", Run: createRunsTable},
	{Name: "0001_01_01_000009_create_activities_table", Run: createActivitiesTable},
	{Name: "0001_01_01_000010_create_inbox_items_table", Run: createInboxItemsTable},
	{Name: "0001_01_01_000011_create_messages_table", Run: createMessagesTable},
	{Name: "0001_01_01_000012_create_bot_notes_table", Run: createBotNotesTable},
	{Name: "0001_01_01_000013_create_watches_table", Run: createWatchesTable},
	{Name: "0001_01_01_000014_create_connections_table", Run: createConnectionsTable},
	{Name: "0001_01_01_000015_create_channel_connections_table", Run: createChannelConnectionsTable},
	{Name: "0001_01_01_000016_create_github_app_configs_table", Run: createGitHubAppConfigsTable},
	{Name: "0001_01_01_000017_create_sandbox_sessions_table", Run: createSandboxSessionsTable},
	{Name: "0001_01_01_000018_create_code_runs_table", Run: createCodeRunsTable},
	{Name: "0001_01_01_000019_create_ai_usages_table", Run: createAIUsagesTable},
	{Name: "0001_01_01_000020_add_season_to_workspaces_table", Run: addSeasonToWorkspacesTable},
}

func uuidID(table *schema.Blueprint) {
	table.UUID("id").Default(db.Raw("(gen_random_uuid())"))
	table.Primary("id")
}

func addTimestamps(table *schema.Blueprint) {
	table.Timestamp("created_at").UseCurrent()
	table.Timestamp("updated_at").UseCurrent()
}
