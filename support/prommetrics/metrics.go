package prommetrics

import (
	"fmt"
	"io"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"go.laravel.com/web"
)

var (
	requestMu sync.Mutex
	requests  = map[seriesKey]*series{}
	// Prometheus reports process and latency wall time, not the application's business clock.
	startedAt = time.Now()
)

type seriesKey struct {
	Method string
	Route  string
	Status string
}

type series struct {
	Count   uint64
	Sum     float64
	Buckets []uint64
}

var durationBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

type Observe struct{}

func (Observe) Handle(r *web.Request, next web.Next) *web.Response {
	start := time.Now()
	response := next(r)
	status := response.Status
	if status == 0 {
		status = 200
	}
	Record(r.Method, r.URL.Path, status, time.Since(start))
	return response
}

func Record(method, path string, status int, duration time.Duration) {
	key := seriesKey{Method: method, Route: normalizeRoute(path), Status: strconv.Itoa(status)}
	seconds := duration.Seconds()
	requestMu.Lock()
	defer requestMu.Unlock()
	item := requests[key]
	if item == nil {
		item = &series{Buckets: make([]uint64, len(durationBuckets)+1)}
		requests[key] = item
	}
	item.Count++
	item.Sum += seconds
	index := sort.SearchFloat64s(durationBuckets, seconds)
	for i := index; i < len(item.Buckets); i++ {
		item.Buckets[i]++
	}
}

func Write(writer io.Writer) {
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)

	fmt.Fprintln(writer, "# HELP dotty_up Whether the Dotty process is running.")
	fmt.Fprintln(writer, "# TYPE dotty_up gauge")
	fmt.Fprintln(writer, "dotty_up 1")
	fmt.Fprintln(writer, "# HELP dotty_process_start_time_seconds Unix start time of the Dotty process.")
	fmt.Fprintln(writer, "# TYPE dotty_process_start_time_seconds gauge")
	fmt.Fprintf(writer, "dotty_process_start_time_seconds %.3f\n", float64(startedAt.UnixNano())/1e9)
	fmt.Fprintln(writer, "# HELP dotty_go_goroutines Number of goroutines.")
	fmt.Fprintln(writer, "# TYPE dotty_go_goroutines gauge")
	fmt.Fprintf(writer, "dotty_go_goroutines %d\n", runtime.NumGoroutine())
	fmt.Fprintln(writer, "# HELP dotty_go_mem_alloc_bytes Bytes of allocated heap objects.")
	fmt.Fprintln(writer, "# TYPE dotty_go_mem_alloc_bytes gauge")
	fmt.Fprintf(writer, "dotty_go_mem_alloc_bytes %d\n", memory.Alloc)
	fmt.Fprintln(writer, "# HELP dotty_go_gc_runs_total Completed GC cycles.")
	fmt.Fprintln(writer, "# TYPE dotty_go_gc_runs_total counter")
	fmt.Fprintf(writer, "dotty_go_gc_runs_total %d\n", memory.NumGC)

	requestMu.Lock()
	snapshot := make(map[seriesKey]series, len(requests))
	for key, item := range requests {
		copySeries := series{Count: item.Count, Sum: item.Sum, Buckets: append([]uint64(nil), item.Buckets...)}
		snapshot[key] = copySeries
	}
	requestMu.Unlock()

	keys := make([]seriesKey, 0, len(snapshot))
	for key := range snapshot {
		keys = append(keys, key)
	}
	sort.Slice(keys, func(i, j int) bool {
		left := keys[i].Method + "|" + keys[i].Route + "|" + keys[i].Status
		right := keys[j].Method + "|" + keys[j].Route + "|" + keys[j].Status
		return left < right
	})

	fmt.Fprintln(writer, "# HELP dotty_http_requests_total Total HTTP requests handled by Dotty.")
	fmt.Fprintln(writer, "# TYPE dotty_http_requests_total counter")
	for _, key := range keys {
		fmt.Fprintf(writer, "dotty_http_requests_total{method=%q,route=%q,status=%q} %d\n",
			key.Method, key.Route, key.Status, snapshot[key].Count)
	}
	fmt.Fprintln(writer, "# HELP dotty_http_request_duration_seconds HTTP request duration in seconds.")
	fmt.Fprintln(writer, "# TYPE dotty_http_request_duration_seconds histogram")
	for _, key := range keys {
		item := snapshot[key]
		for index, upper := range durationBuckets {
			fmt.Fprintf(writer,
				"dotty_http_request_duration_seconds_bucket{method=%q,route=%q,status=%q,le=%q} %d\n",
				key.Method, key.Route, key.Status, strconv.FormatFloat(upper, 'g', -1, 64), item.Buckets[index])
		}
		fmt.Fprintf(writer,
			"dotty_http_request_duration_seconds_bucket{method=%q,route=%q,status=%q,le=\"+Inf\"} %d\n",
			key.Method, key.Route, key.Status, item.Buckets[len(durationBuckets)])
		fmt.Fprintf(writer,
			"dotty_http_request_duration_seconds_sum{method=%q,route=%q,status=%q} %.6f\n",
			key.Method, key.Route, key.Status, item.Sum)
		fmt.Fprintf(writer,
			"dotty_http_request_duration_seconds_count{method=%q,route=%q,status=%q} %d\n",
			key.Method, key.Route, key.Status, item.Count)
	}
}

func normalizeRoute(path string) string {
	if path == "" {
		return "/"
	}
	segments := strings.Split(path, "/")
	for index, segment := range segments {
		if segment == "" {
			continue
		}
		if looksLikeUUID(segment) || allDigits(segment) {
			segments[index] = ":id"
		}
	}
	return strings.Join(segments, "/")
}

func looksLikeUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for index, char := range value {
		if index == 8 || index == 13 || index == 18 || index == 23 {
			if char != '-' {
				return false
			}
			continue
		}
		if !strings.ContainsRune("0123456789abcdefABCDEF", char) {
			return false
		}
	}
	return true
}

func allDigits(value string) bool {
	if value == "" {
		return false
	}
	for _, char := range value {
		if char < '0' || char > '9' {
			return false
		}
	}
	return true
}
