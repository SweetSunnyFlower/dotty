package routes

import (
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/actions"
	"app/models"
)

// Channels authorizes private office subscriptions through the signed-in user's workspace access.
func Channels(channel *routing.Channels) {
	channel.Private("workspaces.{workspace}", func(r *web.Request, user *models.User) (bool, error) {
		workspace, ok, err := actions.OwnedWorkspace(r, r.PathValue("workspace"), user.ID)
		if err != nil {
			return false, err
		}
		return ok && workspace != nil && workspace.OwnerID == user.ID, nil
	})
}
