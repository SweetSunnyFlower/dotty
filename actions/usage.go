package actions

import (
	"context"
	"math"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/support/deepseek"
)

const (
	usageKindChat = "chat"
	usageKindRun  = "run"
	usageKindCode = "code"
)

type DailyUsage struct {
	SpendCapCents       int
	EngineeringCapCents int
	DailyTaskCap        int
	SpentCents          float64
	EngineeringCents    float64
	Tasks               int
	Since               time.Time
	TimeZone            string
}

// LocalDayStart returns the UTC instant of local midnight for the given IANA zone.
func LocalDayStart(now time.Time, timeZone string) time.Time {
	location, err := time.LoadLocation(timeZone)
	if err != nil {
		location = time.UTC
	}
	local := now.In(location)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, location)
}

func DailyUsageForWorkspace(ctx context.Context, workspaceID string, now time.Time) (DailyUsage, error) {
	timeZone, err := workspaceTimeZone(ctx, workspaceID)
	if err != nil {
		return DailyUsage{}, err
	}
	usage := DailyUsage{TimeZone: timeZone, Since: LocalDayStart(now, timeZone)}
	workspace, err := WorkspaceByID(ctx, workspaceID)
	if err != nil {
		return usage, err
	}
	usage.SpendCapCents = workspace.DailySpendCapCents
	usage.EngineeringCapCents = workspace.DailyEngineeringCapCents
	usage.DailyTaskCap = workspace.DailyTaskCap

	usage.SpentCents, err = db.Table("ai_usage").
		WhereEq("workspace_id", workspaceID).
		WhereIn("kind", []string{"chat", "run"}).
		WhereGe("created_at", usage.Since).
		Sum[float64](ctx, "cost_cents")
	if err != nil {
		return usage, err
	}
	usage.EngineeringCents, err = db.Table("ai_usage").
		WhereEq("workspace_id", workspaceID).
		WhereEq("kind", "code").
		WhereGe("created_at", usage.Since).
		Sum[float64](ctx, "cost_cents")
	if err != nil {
		return usage, err
	}
	usage.Tasks, err = model.Query[models.Task]().
		WhereEq("workspace_id", workspaceID).
		WhereGe("created_at", usage.Since).
		Count(ctx)
	return usage, err
}

func workspaceTimeZone(ctx context.Context, workspaceID string) (string, error) {
	workspace, err := WorkspaceByID(ctx, workspaceID)
	if err != nil {
		return "UTC", err
	}
	zones, err := db.Table("profiles").WhereEq("user_id", workspace.OwnerID).Pluck[string](ctx, "timezone")
	if err != nil {
		return "UTC", err
	}
	if len(zones) == 0 || zones[0] == "" {
		return "UTC", err
	}
	return zones[0], nil
}

func recordAIUsage(
	ctx context.Context,
	workspaceID, kind, referenceID, idempotencyKey, model string,
	usage deepseek.Usage,
	costCents float64,
) error {
	_, err := db.Table("ai_usage").InsertOrIgnore(ctx, db.Values{
		"workspace_id": workspaceID, "kind": kind, "reference_id": nullableString(referenceID),
		"idempotency_key": idempotencyKey, "model": model,
		"input_tokens": usage.PromptTokens, "output_tokens": usage.CompletionTokens,
		"cost_cents": costCents,
	})
	return err
}

func nullableString(value string) any {
	if value == "" {
		return nil
	}
	return value
}

func estimateStepCostCents(model string, usage deepseek.Usage) float64 {
	inputPrice := 0.28
	outputPrice := 0.42
	if model == "deepseek-reasoner" {
		inputPrice = 0.55
		outputPrice = 2.19
	}
	return round4(((float64(usage.PromptTokens)*inputPrice + float64(usage.CompletionTokens)*outputPrice) / 1_000_000) * 100)
}

func round4(value float64) float64 {
	return math.Round(value*10000) / 10000
}
