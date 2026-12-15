package inboxanswers

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/support/api"
)

type Input struct {
	Answer string `json:"answer"`
}

func (f *Input) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Answer, rule.Required, rule.Max(4000)).Label("答复"))
}

func Store(r *web.Request) *web.Response {
	input, err := r.Validate[Input]()
	if err != nil {
		return web.Fail(err)
	}
	return result(r, actions.AnswerQuestion(r, r.PathValue("item"), input.Answer))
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
