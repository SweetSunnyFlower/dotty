package migrations

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"sort"

	"go.laravel.com/db"
	"go.laravel.com/schema"
)

//go:embed sql/*.sql
var dottySchema embed.FS

func createDottySchema(ctx context.Context) error {
	names, err := fs.Glob(dottySchema, "sql/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)

	applied, err := appliedDottyMigrations(ctx)
	if err != nil {
		return err
	}

	for _, name := range names {
		if applied[path.Base(name)] {
			continue
		}

		statement, err := dottySchema.ReadFile(name)
		if err != nil {
			return err
		}
		if err := db.Transaction(ctx, func(ctx context.Context) error {
			_, err := db.From(ctx).ExecContext(ctx, string(statement))
			return err
		}); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	return nil
}

func appliedDottyMigrations(ctx context.Context) (map[string]bool, error) {
	applied := make(map[string]bool)

	hasTable, err := schema.HasTable(ctx, "_dotty_migrations")
	if err != nil || !hasTable {
		return applied, err
	}

	names, err := db.Select[string](ctx, "select filename from _dotty_migrations")
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		applied[name] = true
	}

	return applied, nil
}
