package api

import (
	"go.laravel.com/inertia"
	"go.laravel.com/web"
)

func Error(status int, message string) *web.Response {
	return web.JSON(map[string]any{
		"ok":    false,
		"error": message,
	}).WithStatus(status)
}

func OK() *web.Response {
	return web.JSON(map[string]any{"ok": true})
}

// RequestError returns JSON for API requests and a validation redirect with a
// form error for Inertia submissions.
func RequestError(r *web.Request, status int, message, field string) *web.Response {
	if r.ExpectsJSON() {
		return Error(status, message)
	}
	if field == "" {
		field = "form"
	}
	return web.Invalid(field, message)
}

// RequestSuccess preserves the JSON API response while completing an Inertia
// form submission with a redirect.
func RequestSuccess(r *web.Request, payload map[string]any, message, location string) *web.Response {
	if r.ExpectsJSON() {
		return web.JSON(payload)
	}
	if message != "" {
		inertia.Flash(r, "toast", message)
	}
	if location != "" {
		return web.Redirect(location)
	}
	return web.Back()
}
