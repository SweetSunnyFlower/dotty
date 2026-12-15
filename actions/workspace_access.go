package actions

import (
	"context"

	"github.com/google/uuid"
	"go.laravel.com/auth"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
	"app/policies"
)

func WorkspaceByID(ctx context.Context, workspaceID string) (*models.Workspace, error) {
	if _, err := uuid.Parse(workspaceID); err != nil {
		return nil, &db.NotFoundError{Table: "workspaces"}
	}
	workspace, err := model.Find[models.Workspace](ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	return &workspace, nil
}

func AuthorizeWorkspace(ctx context.Context, workspaceID string) (*models.Workspace, error) {
	workspace, err := WorkspaceByID(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	if err := auth.Authorize(ctx, policies.ManageWorkspace(workspace)); err != nil {
		return nil, err
	}
	return workspace, nil
}

func OwnedWorkspace(ctx context.Context, workspaceID, userID string) (*models.Workspace, bool, error) {
	workspace, err := WorkspaceByID(ctx, workspaceID)
	if db.IsNotFound(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	ok, err := auth.Allows(ctx, &models.User{ID: userID}, policies.ManageWorkspace(workspace))
	if err != nil || !ok {
		return nil, false, err
	}
	return workspace, true, nil
}
