package channels

import (
	"context"

	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/support/api"
	"app/support/backendauth"
)

type saveInput struct {
	WebhookURL    string `json:"webhookUrl"`
	SigningSecret string `json:"signingSecret"`
	Name          string `json:"name"`
}

func (f *saveInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.WebhookURL, rule.Required, rule.Max(2400)).Label("Webhook 地址"),
		rule.Field(&f.SigningSecret, rule.Max(512)).Label("签名密钥"),
		rule.Field(&f.Name, rule.Max(80)).Label("群名称"),
	)
}

func Index(r *web.Request) *web.Response {
	status, err := ReadStatus(r, r.PathValue("workspace"), backendauth.UserID(r))
	if err != nil {
		return respond(r, err)
	}
	return web.JSON(map[string]any{"ok": true, "status": status})
}

func ReadStatus(ctx context.Context, workspaceID, userID string) (map[string]any, error) {
	result, err := actions.ChannelStatus(ctx, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	status, _ := result["status"].(map[string]any)
	return status, nil
}

func Update(r *web.Request) *web.Response {
	input, err := r.Validate[saveInput]()
	if err != nil {
		return web.Fail(err)
	}
	err = actions.SaveChannel(r, r.PathValue("workspace"), backendauth.UserID(r), r.PathValue("provider"), actions.ChannelInput{
		WebhookURL: input.WebhookURL, SigningSecret: input.SigningSecret, Name: input.Name,
	})
	if err == nil {
		actions.BroadcastWorkspaceChange(r, r.PathValue("workspace"), "channels", "updated", nil, nil)
	}
	return respond(r, err)
}

func Test(r *web.Request) *web.Response {
	err := actions.TestChannel(r, r.PathValue("workspace"), backendauth.UserID(r), r.PathValue("provider"))
	return respond(r, err)
}

func Unlink(r *web.Request) *web.Response {
	err := actions.UnlinkChannel(r, r.PathValue("workspace"), backendauth.UserID(r), r.PathValue("provider"))
	if err == nil {
		actions.BroadcastWorkspaceChange(r, r.PathValue("workspace"), "channels", "deleted", nil, nil)
	}
	return respond(r, err)
}

func respond(r *web.Request, err error) *web.Response {
	if err == nil {
		return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
	}
	if status, message, ok := actions.Failure(err); ok {
		return api.RequestError(r, status, message, "")
	}
	return web.Fail(err)
}
