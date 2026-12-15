package inboxaccesshandoffs

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/support/api"
)

type Input struct {
	BotID string `json:"botId"`
}

func (f *Input) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.BotID, rule.Required, rule.UUID).Label("Bot"))
}

func Store(r *web.Request) *web.Response {
	input, err := r.Validate[Input]()
	if err != nil {
		return web.Fail(err)
	}
	return result(r, actions.HandOffForApp(r, r.PathValue("item"), input.BotID))
}

func result(r *web.Request, err error) *web.Response {
	if err == nil {
		return api.RequestSuccess(r, map[string]any{"ok": true}, "", "")
	}
	if status, message, ok := actions.Failure(err); ok {
		return api.RequestError(r, status, message, "")
	}
	return web.Fail(err)
}
