package migrations

import (
	"context"

	"go.laravel.com/db"
)

func dropLegacyPgBoss(ctx context.Context) error {
	_, err := db.Unprepared(ctx, `drop schema if exists pgboss cascade;`)
	return err
}
