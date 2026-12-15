package migrations

import (
	"context"

	"go.laravel.com/db"
)

func addChannelConnections(ctx context.Context) error {
	_, err := db.Unprepared(ctx, `
		create table if not exists public.channel_connections (
			workspace_id uuid not null references public.workspaces (id) on delete cascade,
			provider text not null check (provider in ('wecom', 'dingtalk', 'feishu')),
			name text not null default '',
			webhook_url text not null,
			signing_secret text not null default '',
			last_tested_at timestamptz,
			created_at timestamptz not null default now(),
			updated_at timestamptz not null default now(),
			primary key (workspace_id, provider)
		);

		alter table public.channel_connections enable row level security;
		revoke all on public.channel_connections from anon, authenticated, service_role;

		delete from public.chat_state_cache
		where key_prefix = 'chat-sdk' and cache_key like 'slack:installation:%';
		delete from public.connections where provider in ('telegram', 'slack');
		drop table if exists public.telegram_link_codes;
	`)
	return err
}
