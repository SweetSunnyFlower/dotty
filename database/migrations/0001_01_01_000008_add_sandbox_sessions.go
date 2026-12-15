package migrations

import (
	"context"

	"go.laravel.com/db"
)

func addSandboxSessions(ctx context.Context) error {
	_, err := db.Unprepared(ctx, `
		create table if not exists public.sandbox_sessions (
			id uuid primary key default gen_random_uuid(),
			workspace_id uuid not null references public.workspaces (id) on delete cascade,
			bot_id uuid not null unique,
			created_at timestamptz not null default now(),
			updated_at timestamptz not null default now(),
			foreign key (bot_id, workspace_id) references public.bots (id, workspace_id) on delete cascade
		);

		create index if not exists sandbox_sessions_workspace_idx
			on public.sandbox_sessions (workspace_id);

		alter table public.sandbox_sessions enable row level security;
		revoke all on public.sandbox_sessions from anon, authenticated, service_role;
	`)
	return err
}
