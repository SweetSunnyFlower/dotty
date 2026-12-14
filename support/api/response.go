package api

import (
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
