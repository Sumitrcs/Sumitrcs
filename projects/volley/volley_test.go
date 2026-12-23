package volley

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ---- histogram ---------------------------------------------------------------

func TestBucketsAreContiguousAndNarrow(t *testing.T) {
	prev := -1
	for us := uint64(0); us < 2_000_000; us++ {
		b := bucket(us)
		if b != prev && b != prev+1 {
			t.Fatalf("bucket jumped from %d to %d at %d µs", prev, b, us)
		}
		if bucketUpper(b) < us {
			t.Fatalf("%d µs is above its bucket's upper bound %d", us, bucketUpper(b))
		}
		if us >= 64 && float64(bucketUpper(b)-us) > float64(us)/64 {
			t.Fatalf("bucket for %d µs is too wide (upper %d)", us, bucketUpper(b))
		}
		prev = b
	}
}

func TestPercentilesMatchSortingWithinTwoPercent(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for round := 0; round < 20; round++ {
		var h Histogram
		values := make([]time.Duration, 1+rng.Intn(20_000))
		for i := range values {
			// Log-normal-ish: mostly fast, a long slow tail, like real servers.
			values[i] = time.Duration(float64(time.Millisecond) * (1 + rng.ExpFloat64()*rng.ExpFloat64()*20))
			h.Record(values[i])
		}
		sort.Slice(values, func(i, j int) bool { return values[i] < values[j] })
		for _, p := range []float64{1, 50, 90, 95, 99, 99.9, 100} {
			rank := int(float64(len(values))*p/100+0.999999) - 1
			exact := values[max(rank, 0)]
			got := h.Percentile(p)
			if diff := float64(got-exact) / float64(exact); diff < -0.001 || diff > 0.02 {
				t.Errorf("p%v: got %v, exact %v (%.2f%%)", p, got, exact, diff*100)
			}
		}
		if h.Min() != values[0] || h.Max() != values[len(values)-1] || h.Count() != uint64(len(values)) {
			t.Errorf("min/max/count wrong")
		}
	}
}

func TestHistogramMergeAndEmpty(t *testing.T) {
	var a, b, empty Histogram
	if empty.Percentile(50) != 0 || empty.Mean() != 0 || empty.Bars(5) != nil {
		t.Error("empty histogram")
	}
	for i := 1; i <= 100; i++ {
		a.Record(time.Duration(i) * time.Millisecond)
		b.Record(time.Duration(i+100) * time.Millisecond)
	}
	a.Merge(&b)
	a.Merge(&empty)
	if a.Count() != 200 || a.Min() != time.Millisecond || a.Max() != 200*time.Millisecond {
		t.Fatalf("merged: %d %v %v", a.Count(), a.Min(), a.Max())
	}
	if a.Mean() != 100500*time.Microsecond {
		t.Errorf("mean %v", a.Mean())
	}
	bars := a.Bars(4)
	var total uint64
	for _, bar := range bars {
		total += bar.Count
	}
	if len(bars) != 4 || total != 200 || bars[0].From != time.Millisecond || bars[3].To != 200*time.Millisecond {
		t.Errorf("bars %+v", bars)
	}
}

// ---- running against real local servers ------------------------------------

func TestCountsLatencyAndConcurrency(t *testing.T) {
	var inFlight, peak, hits int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt64(&inFlight, 1)
		for {
			p := atomic.LoadInt64(&peak)
			if n <= p || atomic.CompareAndSwapInt64(&peak, p, n) {
				break
			}
		}
		atomic.AddInt64(&hits, 1)
		time.Sleep(20 * time.Millisecond)
		atomic.AddInt64(&inFlight, -1)
		io.WriteString(w, "hello")
	}))
	defer srv.Close()

	res, err := Run(context.Background(), Config{URL: srv.URL, Requests: 100, Concurrency: 10}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Requests != 100 || hits != 100 || res.Statuses[200] != 100 || res.Bytes != 500 {
		t.Fatalf("requests %d, hits %d, statuses %v, bytes %d", res.Requests, hits, res.Statuses, res.Bytes)
	}
	if peak != 10 || res.MaxActive != 10 || res.Workers != 10 {
		t.Errorf("peak concurrency: server saw %d, client %d", peak, res.MaxActive)
	}
	if p50 := res.Latency.Percentile(50); p50 < 20*time.Millisecond || p50 > 60*time.Millisecond {
		t.Errorf("p50 %v, expected about 20ms", p50)
	}
	// 100 requests of 20 ms, 10 at a time: about 200 ms, certainly not 2 s.
	if res.Elapsed < 190*time.Millisecond || res.Elapsed > time.Second {
		t.Errorf("elapsed %v", res.Elapsed)
	}
}

func TestQPSLimit(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer srv.Close()
	start := time.Now()
	res, err := Run(context.Background(), Config{URL: srv.URL, Requests: 20, Concurrency: 5, QPS: 40}, nil)
	if err != nil {
		t.Fatal(err)
	}
	// 20 requests at 40 per second take about half a second.
	if took := time.Since(start); took < 450*time.Millisecond || took > 900*time.Millisecond {
		t.Errorf("20 requests at 40/s took %v", took)
	}
	if res.Requests != 20 {
		t.Errorf("requests %d", res.Requests)
	}
}

func TestDurationMode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(5 * time.Millisecond) }))
	defer srv.Close()
	res, err := Run(context.Background(), Config{URL: srv.URL, Duration: 300 * time.Millisecond, Concurrency: 4}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Elapsed > 600*time.Millisecond {
		t.Errorf("ran for %v", res.Elapsed)
	}
	// About 4 workers × 300 ms / 5 ms = 240 requests; anything in that region.
	if res.Requests < 80 || res.Requests > 260 || len(res.Errors) != 0 {
		t.Errorf("requests %d, errors %v", res.Requests, res.Errors)
	}
}

func TestCancelStopsEarly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { time.Sleep(10 * time.Millisecond) }))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	res, err := Run(ctx, Config{URL: srv.URL, Requests: 1_000_000, Concurrency: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Elapsed > 500*time.Millisecond || res.Requests == 0 || res.Requests > 40 {
		t.Errorf("elapsed %v, requests %d", res.Elapsed, res.Requests)
	}
	if len(res.Errors) != 0 {
		t.Errorf("requests cut off by the stop must not count as errors: %v", res.Errors)
	}
}

func TestStatusesErrorsAndTimeouts(t *testing.T) {
	var n int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch atomic.AddInt64(&n, 1) % 3 {
		case 0:
			w.WriteHeader(http.StatusServiceUnavailable)
		case 1:
			time.Sleep(300 * time.Millisecond) // slower than the timeout
		}
	}))
	defer srv.Close()
	res, err := Run(context.Background(), Config{URL: srv.URL, Requests: 30, Concurrency: 3, Timeout: 100 * time.Millisecond}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Statuses[503] != 10 || res.Statuses[200] != 10 || res.Errors["timeout"] != 10 || res.Requests != 30 {
		t.Errorf("statuses %v, errors %v", res.Statuses, res.Errors)
	}
	if res.Latency.Count() != 20 {
		t.Errorf("only answered requests have a latency: %d", res.Latency.Count())
	}

	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	res, err = Run(context.Background(), Config{URL: "http://" + addr + "/", Requests: 5, Concurrency: 2}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Errors["connection refused"] != 5 {
		t.Errorf("errors %v", res.Errors)
	}
}

func TestMethodHeadersAndBody(t *testing.T) {
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		seen = append(seen, r.Method+" "+r.Header.Get("Authorization")+" "+r.Header.Get("Content-Type")+" "+string(b))
		mu.Unlock()
	}))
	defer srv.Close()
	h := http.Header{}
	h.Set("Authorization", "Bearer abc")
	h.Set("Content-Type", "application/json")
	_, err := Run(context.Background(), Config{URL: srv.URL, Method: "POST", Headers: h, Body: []byte(`{"q":1}`), Requests: 3, Concurrency: 3}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range seen {
		if s != `POST Bearer abc application/json {"q":1}` {
			t.Errorf("server saw %q", s)
		}
	}
	if len(seen) != 3 {
		t.Errorf("%d requests", len(seen))
	}
}

func TestConfigValidation(t *testing.T) {
	for _, c := range []Config{
		{URL: "example.com", Requests: 1},
		{URL: "http://x", Requests: 0},
		{URL: "http://x", Requests: 1, QPS: -1},
	} {
		if _, err := Run(context.Background(), c, nil); err == nil {
			t.Errorf("%+v should be rejected", c)
		}
	}
	c := Config{URL: "http://x", Requests: 3, Concurrency: 50}
	if err := c.validate(); err != nil || c.Concurrency != 3 || c.Method != "GET" || c.Timeout != 20*time.Second {
		t.Errorf("defaults: %+v %v", c, err)
	}
}

func TestReports(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing" {
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	cfg := Config{URL: srv.URL, Requests: 10, Concurrency: 2}
	res, _ := Run(context.Background(), cfg, nil)
	res.Errors["timeout"] = 2 // as if two had failed
	var out bytes.Buffer
	WriteReport(&out, cfg, res)
	text := out.String()
	for _, want := range []string{"10 requests in", "2 workers", "requests/second", "Latency", "p99", "Distribution", "■", "Responses", "  200  10", "Errors (no response)", "  2  timeout"} {
		if !strings.Contains(text, want) {
			t.Errorf("report missing %q:\n%s", want, text)
		}
	}
	out.Reset()
	if err := WriteJSON(&out, res); err != nil {
		t.Fatal(err)
	}
	var s Summary
	if err := json.Unmarshal(out.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	if s.Requests != 10 || s.Statuses["200"] != 10 || s.LatencyMs["p50"] == nil {
		t.Errorf("json %+v", s)
	}
	if humanBytes(1536) != "1.5 KiB" || humanBytes(10) != "10 B" || round(12345678*time.Nanosecond) != 12350*time.Microsecond {
		t.Error("formatting helpers")
	}
}
