package migrations

import (
	"context"
	"embed"
	"fmt"
	"io/fs"
	"sort"

	"go.laravel.com/db"
)

//go:embed sql/*.sql
var dottySchema embed.FS

func createDottySchema(ctx context.Context) error {
	names, err := fs.Glob(dottySchema, "sql/*.sql")
	if err != nil {
		return err
	}
	sort.Strings(names)

	for _, name := range names {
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
