package policies

import (
	"context"

	"go.laravel.com/auth"

	"app/models"
)

func ViewWorkspace(workspace *models.Workspace) auth.Ability[models.User] {
	return ownWorkspace(workspace)
}

func ManageWorkspace(workspace *models.Workspace) auth.Ability[models.User] {
	return ownWorkspace(workspace)
}

func DeleteWorkspace(workspace *models.Workspace) auth.Ability[models.User] {
	return ownWorkspace(workspace)
}

func CreateWorkspace() auth.Ability[models.User] {
	return func(_ context.Context, _ *models.User) error { return nil }
}

func ownWorkspace(workspace *models.Workspace) auth.Ability[models.User] {
	return func(_ context.Context, user *models.User) error {
		if workspace == nil || user == nil || workspace.OwnerID != user.ID {
			return auth.DenyAsNotFound()
		}
		return nil
	}
}
