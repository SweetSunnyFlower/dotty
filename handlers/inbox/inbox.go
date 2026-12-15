package inbox

import (
	"go.laravel.com/validation"
	"go.laravel.com/validation/rule"
	"go.laravel.com/web"

	"app/actions"
	"app/support/api"
)

type approvalInput struct {
	Decision string              `json:"decision"`
	Edits    []map[string]string `json:"edits"`
	Note     string              `json:"note"`
}

func (f *approvalInput) Rules() validation.Rules {
	return validation.For(f,
		rule.Field(&f.Decision, rule.Required, rule.In("approve", "reject")).Label("审批决定"),
		rule.Field(&f.Edits, rule.Max(20)).Label("修改内容"),
		rule.Field(&f.Note, rule.Max(4000)).Label("备注"),
	)
}

type answerInput struct {
	Answer string `json:"answer"`
}

func (f *answerInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.Answer, rule.Required, rule.Max(4000)).Label("答复"))
}

type handoffInput struct {
	BotID string `json:"botId"`
}

func (f *handoffInput) Rules() validation.Rules {
	return validation.For(f, rule.Field(&f.BotID, rule.Required, rule.UUID).Label("Bot"))
}

func DecideApproval(r *web.Request) *web.Response {
	input, err := r.Validate[approvalInput]()
	if err != nil {
		return web.Fail(err)
	}
	err = actions.DecideApproval(r, r.PathValue("item"), actions.ApprovalInput{
		Decision: input.Decision,
		Edits:    input.Edits,
		Note:     input.Note,
	})
	return result(r, err)
}

func AnswerQuestion(r *web.Request) *web.Response {
	input, err := r.Validate[answerInput]()
	if err != nil {
		return web.Fail(err)
	}
	return result(r, actions.AnswerQuestion(r, r.PathValue("item"), input.Answer))
}

func SkipQuestion(r *web.Request) *web.Response {
	return result(r, actions.SkipQuestion(r, r.PathValue("item")))
}

func DeclineAccess(r *web.Request) *web.Response {
	return result(r, actions.DeclineAccess(r, r.PathValue("item")))
}

func GrantAccess(r *web.Request) *web.Response {
	return result(r, actions.GrantAppAccess(r, r.PathValue("item")))
}

func HandOffAccess(r *web.Request) *web.Response {
	input, err := r.Validate[handoffInput]()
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
