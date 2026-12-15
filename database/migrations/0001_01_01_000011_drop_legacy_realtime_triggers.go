package migrations

import (
	"context"

	"go.laravel.com/db"
)

func dropLegacyRealtimeTriggers(ctx context.Context) error {
	tables := []string{
		"departments", "bots", "tasks", "runs", "activity", "inbox_items",
		"messages", "routines", "code_runs",
	}
	for _, table := range tables {
		if _, err := db.Unprepared(ctx, `drop trigger if exists `+table+`_dotty_notify on public.`+table+`;`); err != nil {
			return err
		}
	}
	_, err := db.Unprepared(ctx, `drop function if exists public.notify_dotty_change();`)
	return err
}
