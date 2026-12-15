package commands

import (
	"context"

	"go.laravel.com/date"
	"go.laravel.com/schedule"

	"app/actions"
)

func Schedule(_ context.Context, s *schedule.Schedule) {
	s.Call("agents:expire-inbox", func(ctx context.Context) error {
		_, err := actions.ExpireStaleInbox(ctx)
		return err
	}).EveryMinute().WithoutOverlapping()

	s.Call("agents:dispatch-routines", func(ctx context.Context) error {
		_, _, err := actions.DispatchDueRoutines(ctx, date.Now(ctx))
		return err
	}).EveryMinute().WithoutOverlapping()
}
