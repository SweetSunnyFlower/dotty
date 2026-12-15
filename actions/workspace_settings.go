package actions

import (
	"context"

	"go.laravel.com/auth"
	"go.laravel.com/date"

	"app/policies"
)

type WorkspaceSettings struct {
	Name                  string    `json:"name"`
	Icon                  string    `json:"icon"`
	Season                string    `json:"season"`
	DailySpendCapCents    int       `json:"dailySpendCapCents"`
	DailyEngineeringCents int       `json:"dailyEngineeringCapCents"`
	PerRunCapCents        int       `json:"perRunCapCents"`
	DailyTaskCap          int       `json:"dailyTaskCap"`
	TimeZone              string    `json:"timezone"`
	Today                 UsageView `json:"today"`
}

type UsageView struct {
	SpentCents       float64 `json:"spentCents"`
	EngineeringCents float64 `json:"engineeringCents"`
	Tasks            int     `json:"tasks"`
}

func ReadWorkspaceSettings(ctx context.Context, workspaceID string) (WorkspaceSettings, error) {
	workspace, err := WorkspaceByID(ctx, workspaceID)
	if err != nil {
		return WorkspaceSettings{}, err
	}
	if err := auth.Authorize(ctx, policies.ViewWorkspace(workspace)); err != nil {
		return WorkspaceSettings{}, err
	}
	usage, err := DailyUsageForWorkspace(ctx, workspaceID, date.Now(ctx))
	if err != nil {
		return WorkspaceSettings{}, err
	}
	return WorkspaceSettings{
		Name:                  workspace.Name,
		Icon:                  workspace.Icon,
		Season:                seasonOrDefault(workspace.Season),
		DailySpendCapCents:    workspace.DailySpendCapCents,
		DailyEngineeringCents: workspace.DailyEngineeringCapCents,
		PerRunCapCents:        perRunCapCents,
		DailyTaskCap:          workspace.DailyTaskCap,
		TimeZone:              usage.TimeZone,
		Today: UsageView{
			SpentCents:       usage.SpentCents,
			EngineeringCents: usage.EngineeringCents,
			Tasks:            usage.Tasks,
		},
	}, nil
}

func seasonOrDefault(season string) string {
	switch season {
	case "spring", "summer", "autumn", "winter":
		return season
	default:
		return "summer"
	}
}
