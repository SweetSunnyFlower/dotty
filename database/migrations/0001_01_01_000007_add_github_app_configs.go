package migrations

import (
	"context"

	"go.laravel.com/db"
)

func addGitHubAppConfigs(ctx context.Context) error {
	_, err := db.Unprepared(ctx, `
		create table if not exists public.github_app_configs (
			workspace_id uuid primary key references public.workspaces (id) on delete cascade,
			app_id text not null,
			slug text not null,
			private_key text not null,
			client_id text not null,
			client_secret text not null,
			webhook_secret text not null,
			created_at timestamptz not null default now(),
			updated_at timestamptz not null default now()
		);

		alter table public.github_app_configs enable row level security;
		revoke all on public.github_app_configs from anon, authenticated, service_role;
	`)
	return err
}
