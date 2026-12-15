package migrations

import (
	"context"

	"go.laravel.com/db"
)

func addUserRememberToken(ctx context.Context) error {
	_, err := db.Unprepared(ctx, `
		alter table public."user"
			add column if not exists remember_token text;
	`)
	return err
}
