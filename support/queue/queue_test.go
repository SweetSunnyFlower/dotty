package queue_test

import (
	"context"
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"

	"app/support/queue"
	"app/tests"
)

func TestEnqueueClaimCompleteRetryAndGrouping(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	ensureQueueSchema(t, client)
	q := queue.New()

	first, err := q.Enqueue(ctx, "bot-run", map[string]any{"taskId": "one"}, queue.Options{
		IdempotencyKey: "task-one",
		GroupID:        "bot-a",
	})
	if err != nil || first == "" {
		t.Fatalf("enqueue first: id=%q err=%v", first, err)
	}
	duplicate, err := q.Enqueue(ctx, "bot-run", map[string]any{"taskId": "one"}, queue.Options{
		IdempotencyKey: "task-one",
		GroupID:        "bot-a",
	})
	if err != nil || duplicate != first {
		t.Fatalf("idempotent enqueue returned %q, want %q (err=%v)", duplicate, first, err)
	}
	second, err := q.Enqueue(ctx, "bot-run", map[string]any{"taskId": "two"}, queue.Options{
		IdempotencyKey: "task-two",
		GroupID:        "bot-a",
	})
	if err != nil || second == "" {
		t.Fatalf("enqueue second: id=%q err=%v", second, err)
	}

	job, err := q.Claim(ctx, "bot-run")
	if err != nil || job == nil {
		t.Fatalf("claim first: job=%v err=%v", job, err)
	}
	if job.ID != first || job.Data.V["taskId"] != "one" {
		t.Fatalf("unexpected first job: %#v", job)
	}
	blocked, err := q.Claim(ctx, "bot-run")
	if err != nil || blocked != nil {
		t.Fatalf("same group should be blocked: job=%v err=%v", blocked, err)
	}
	if err := q.Complete(ctx, *job, map[string]any{"status": "done"}); err != nil {
		t.Fatal(err)
	}
	next, err := q.Claim(ctx, "bot-run")
	if err != nil || next == nil || next.ID != second {
		t.Fatalf("second job did not become claimable: job=%v err=%v", next, err)
	}

	if err := q.Fail(ctx, *next, map[string]any{"error": "temporary"}); err != nil {
		t.Fatal(err)
	}
	state, retryCount, err := jobState(ctx, next.ID)
	if err != nil || state != "retry" || retryCount != 1 {
		t.Fatalf("state=%q retry=%d err=%v", state, retryCount, err)
	}
	if _, err := db.Exec(ctx,
		`update pgboss.job set start_after = now() - interval '1 second' where id = cast(? as uuid)`,
		next.ID,
	); err != nil {
		t.Fatal(err)
	}
	next, err = q.Claim(ctx, "bot-run")
	if err != nil || next == nil {
		t.Fatalf("retry claim failed: %v %v", next, err)
	}
	if err := q.Fail(ctx, *next, map[string]any{"error": "temporary again"}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx,
		`update pgboss.job set start_after = now() - interval '1 second' where id = cast(? as uuid)`,
		next.ID,
	); err != nil {
		t.Fatal(err)
	}
	next, err = q.Claim(ctx, "bot-run")
	if err != nil || next == nil {
		t.Fatalf("second retry claim failed: %v %v", next, err)
	}
	if err := q.Fail(ctx, *next, map[string]any{"error": "permanent"}); err != nil {
		t.Fatal(err)
	}
	state, retryCount, err = jobState(ctx, next.ID)
	if err != nil || state != "failed" || retryCount != 2 {
		t.Fatalf("final state=%q retry=%d err=%v", state, retryCount, err)
	}
}

func TestRecoverExpiredReactivatesStaleActiveJob(t *testing.T) {
	client := tests.New(t)
	ctx := client.Context()
	ensureQueueSchema(t, client)
	q := queue.New()

	id, err := q.Enqueue(ctx, "bot-run", map[string]any{"taskId": "stale"}, queue.Options{})
	if err != nil || id == "" {
		t.Fatalf("enqueue: id=%q err=%v", id, err)
	}
	job, err := q.Claim(ctx, "bot-run")
	if err != nil || job == nil {
		t.Fatalf("claim: job=%v err=%v", job, err)
	}
	if _, err := db.Exec(ctx,
		`update pgboss.job set heartbeat_on = now() - interval '2 minutes' where id = cast(? as uuid)`,
		id,
	); err != nil {
		t.Fatal(err)
	}
	recovered, err := q.RecoverExpired(ctx, "bot-run")
	if err != nil || recovered != 1 {
		t.Fatalf("recovered=%d err=%v", recovered, err)
	}
	state, retryCount, err := jobState(ctx, id)
	if err != nil || state != "retry" || retryCount != 1 {
		t.Fatalf("state=%q retry=%d err=%v", state, retryCount, err)
	}
}

func jobState(ctx context.Context, id string) (string, int, error) {
	row, err := db.SelectOne[struct {
		State      string `db:"state"`
		RetryCount int    `db:"retry_count"`
	}](ctx, `select state::text, retry_count from pgboss.job where id = cast(? as uuid)`, id)
	return row.State, row.RetryCount, err
}

func ensureQueueSchema(t *testing.T, client *laraveltest.Client) {
	t.Helper()
	_, err := db.From(client.Context()).ExecContext(client.Context(), `
	  create schema pgboss;
	  create type pgboss.job_state as enum ('created','retry','active','completed','cancelled','failed');
	  create table pgboss.queue (
	    name text primary key,
	    policy text not null default 'standard',
	    dead_letter text,
	    expire_seconds integer not null default 900,
	    deletion_seconds integer not null default 604800,
	    retention_seconds integer not null default 604800,
	    retry_limit integer not null default 2,
	    retry_delay integer not null default 5,
	    retry_backoff boolean not null default true,
	    retry_delay_max integer,
	    heartbeat_seconds integer not null default 30,
	    notify boolean not null default false
	  );
	  create table pgboss.job (
	    id uuid primary key,
	    name text not null references pgboss.queue(name),
	    data jsonb,
	    priority integer not null default 0,
	    state pgboss.job_state not null default 'created',
	    retry_limit integer not null default 2,
	    retry_count integer not null default 0,
	    retry_delay integer not null default 5,
	    retry_backoff boolean not null default true,
	    retry_delay_max integer,
	    expire_seconds integer not null default 900,
	    deletion_seconds integer not null default 604800,
	    singleton_key text,
	    group_id text,
	    start_after timestamptz not null default now(),
	    created_on timestamptz not null default now(),
	    started_on timestamptz,
	    completed_on timestamptz,
	    keep_until timestamptz not null default now() + interval '7 days',
	    output jsonb,
	    dead_letter text,
	    policy text,
	    heartbeat_on timestamptz,
	    heartbeat_seconds integer,
	    blocked boolean not null default false
	  );
	  insert into pgboss.queue (name) values ('bot-run');
	`)
	if err != nil {
		t.Fatal(err)
	}
}
