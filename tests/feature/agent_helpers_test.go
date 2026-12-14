package feature_test

import (
	"testing"

	"go.laravel.com/db"
	"go.laravel.com/laraveltest"
)

func ensureTestQueue(t *testing.T, client *laraveltest.Client) {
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
	  insert into pgboss.queue (name) values ('bot-run'), ('dispatch-routines'), ('engineering-run');
	`)
	if err != nil {
		t.Fatal(err)
	}
}
