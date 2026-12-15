package migrations

import (
	"context"

	"go.laravel.com/db"
)

func addUsageAndIdempotency(ctx context.Context) error {
	_, err := db.Unprepared(ctx, `
		create table if not exists public.ai_usage (
			id uuid primary key default gen_random_uuid(),
			workspace_id uuid not null references public.workspaces (id) on delete cascade,
			kind text not null check (kind in ('chat', 'run', 'code')),
			reference_id text,
			idempotency_key text not null unique,
			model text not null,
			input_tokens integer not null default 0,
			output_tokens integer not null default 0,
			cost_cents numeric(12, 4) not null default 0,
			created_at timestamptz not null default now()
		);
		create index if not exists ai_usage_workspace_created_idx
			on public.ai_usage (workspace_id, created_at desc);
		create index if not exists ai_usage_workspace_kind_created_idx
			on public.ai_usage (workspace_id, kind, created_at desc);

		insert into public.ai_usage (
			workspace_id, kind, reference_id, idempotency_key, model,
			input_tokens, output_tokens, cost_cents, created_at
		)
		select
			r.workspace_id, 'run', r.id::text, 'legacy-run:' || r.id,
			coalesce(b.model, 'deepseek-chat'), r.input_tokens, r.output_tokens,
			r.cost_cents, coalesce(r.ended_at, r.created_at)
		from public.runs r
		left join public.bots b on b.id = r.bot_id
		where r.input_tokens > 0 or r.output_tokens > 0 or r.cost_cents > 0
		on conflict (idempotency_key) do nothing;

		insert into public.ai_usage (
			workspace_id, kind, reference_id, idempotency_key, model,
			input_tokens, output_tokens, cost_cents, created_at
		)
		select
			c.workspace_id, 'code', c.id::text, 'legacy-code:' || c.id,
			coalesce(b.model, 'deepseek-chat'), 0, 0,
			c.cost_cents, coalesce(c.finished_at, c.created_at)
		from public.code_runs c
		left join public.bots b on b.id = c.bot_id
		where c.cost_cents > 0
		on conflict (idempotency_key) do nothing;

		alter table public.tasks
			add column if not exists idempotency_key text;
		create unique index if not exists tasks_idempotency_key_unique
			on public.tasks (idempotency_key) where idempotency_key is not null;

		create unique index if not exists inbox_waitpoint_token_unique
			on public.inbox_items (waitpoint_token_id) where waitpoint_token_id is not null;
	`)
	return err
}
