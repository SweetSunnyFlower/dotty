package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000002_create_jobs_table", Run: createJobsTable},
	{Name: "0001_01_01_000003_create_dotty_schema", Run: createDottySchema},
	{Name: "0001_01_01_000004_create_pgboss_schema", Run: createPgbossSchema},
	{Name: "0001_01_01_000005_add_usage_and_idempotency", Run: addUsageAndIdempotency},
	{Name: "0001_01_01_000006_add_channel_connections", Run: addChannelConnections},
	{Name: "0001_01_01_000007_add_github_app_configs", Run: addGitHubAppConfigs},
	{Name: "0001_01_01_000008_add_sandbox_sessions", Run: addSandboxSessions},
	{Name: "0001_01_01_000009_add_user_remember_token", Run: addUserRememberToken},
	{Name: "0001_01_01_000010_drop_legacy_pgboss", Run: dropLegacyPgBoss},
	{Name: "0001_01_01_000011_drop_legacy_realtime_triggers", Run: dropLegacyRealtimeTriggers},
}
