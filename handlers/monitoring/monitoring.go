package monitoring

import (
	"bytes"

	"go.laravel.com/web"

	"app/support/prommetrics"
)

func Metrics(r *web.Request) *web.Response {
	_ = r
	var output bytes.Buffer
	prommetrics.Write(&output)
	return web.Text(output.String()).
		WithHeader("Content-Type", "text/plain; version=0.0.4; charset=utf-8").
		WithHeader("Cache-Control", "no-store")
}
