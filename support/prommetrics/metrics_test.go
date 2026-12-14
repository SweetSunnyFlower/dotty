package prommetrics

import (
	"bytes"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestMetricsRenderPrometheusHistogram(t *testing.T) {
	requestMu.Lock()
	requests = map[seriesKey]*series{}
	requestMu.Unlock()

	const id = "123e4567-e89b-12d3-a456-426614174000"
	var group sync.WaitGroup
	for range 5 {
		group.Add(1)
		go func() {
			defer group.Done()
			Record("GET", "/api/workspaces/"+id+"/office", 200, 25*time.Millisecond)
		}()
	}
	group.Wait()

	var output bytes.Buffer
	Write(&output)
	text := output.String()
	for _, expected := range []string{
		`dotty_http_requests_total{method="GET",route="/api/workspaces/:id/office",status="200"} 5`,
		`dotty_http_request_duration_seconds_count{method="GET",route="/api/workspaces/:id/office",status="200"} 5`,
		`dotty_http_request_duration_seconds_bucket{method="GET",route="/api/workspaces/:id/office",status="200",le="+Inf"} 5`,
		"dotty_up 1",
	} {
		if !strings.Contains(text, expected) {
			t.Fatalf("metrics output is missing %q:\n%s", expected, text)
		}
	}
	if strings.Contains(text, id) {
		t.Fatalf("UUID leaked into metric label: %s", fmt.Sprint(text))
	}
}
