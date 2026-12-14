package health

import "go.laravel.com/web"

func Show(*web.Request) *web.Response {
	return web.JSON(map[string]any{
		"ok":      true,
		"service": "flower-bot",
	})
}
