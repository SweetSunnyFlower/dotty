package inboxapprovals

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/support/api"
)

type Input struct {
	Decision string              `json:"decision"`
	Edits    []map[string]string `json:"edits"`
	Note     string              `json:"note"`
}

func (f *Input) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Decision, rule.Required, rule.In("approve", "reject")).Label("审批决定"),
		rule.Field(&f.Edits, rule.Max(20)).Label("修改内容"),
		rule.Field(&f.Note, rule.Max(4000)).Label("备注"),
	)
}

func Store(r *web.Request) *web.Response {
	input, err := r.Validate[Input]()
	if err != nil {
		return web.Fail(err)
	}
	err = actions.DecideApproval(r, r.PathValue("item"), actions.ApprovalInput{
		Decision: input.Decision, Edits: input.Edits, Note: input.Note,
	})
	return result(r, err)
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
