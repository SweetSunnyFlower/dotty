package inbox

import (
	"go.laravel.com/web"

	"app/actions"
	"app/support/api"
)

type approvalInput struct {
	Decision string              `json:"decision"`
	Edits    []map[string]string `json:"edits"`
	Note     string              `json:"note"`
}

type answerInput struct {
	Answer string `json:"answer"`
}

type handoffInput struct {
	BotID string `json:"botId"`
}

func DecideApproval(r *web.Request) *web.Response {
	var input approvalInput
	if err := r.BindInto(&input); err != nil {
		return web.Fail(err)
	}
	err := actions.DecideApproval(r, r.PathValue("item"), actions.ApprovalInput{
		Decision: input.Decision,
		Edits:    input.Edits,
		Note:     input.Note,
	})
	return result(err)
}

func AnswerQuestion(r *web.Request) *web.Response {
	var input answerInput
	if err := r.BindInto(&input); err != nil {
		return web.Fail(err)
	}
	return result(actions.AnswerQuestion(r, r.PathValue("item"), input.Answer))
}

func SkipQuestion(r *web.Request) *web.Response {
	return result(actions.SkipQuestion(r, r.PathValue("item")))
}

func DeclineAccess(r *web.Request) *web.Response {
	return result(actions.DeclineAccess(r, r.PathValue("item")))
}

func GrantAccess(r *web.Request) *web.Response {
	return result(actions.GrantAppAccess(r, r.PathValue("item")))
}

func HandOffAccess(r *web.Request) *web.Response {
	var input handoffInput
	if err := r.BindInto(&input); err != nil {
		return web.Fail(err)
	}
	return result(actions.HandOffForApp(r, r.PathValue("item"), input.BotID))
}

func result(err error) *web.Response {
	if err == nil {
		return api.OK()
	}
	if status, message, ok := actions.Failure(err); ok {
		return api.Error(status, message)
	}
	return web.Fail(err)
}
