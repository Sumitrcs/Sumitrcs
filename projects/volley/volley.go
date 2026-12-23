// Package volley is an HTTP load tester: it sends many requests to a URL,
// from many workers at once, and reports how fast and how reliably the
// server answered.
package volley

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"
)

type Config struct {
	URL         string
	Method      string
	Headers     http.Header
	Body        []byte
	Requests    int           // total requests (0 = no limit; then Duration must be set)
	Concurrency int           // workers sending at the same time
	Duration    time.Duration // stop after this long (0 = no limit)
	QPS         float64       // overall requests per second (0 = as fast as possible)
	Timeout     time.Duration // per request
}

// Result is what a run measured.
type Result struct {
	Latency   Histogram         // successful answers (any HTTP status)
	Statuses  map[int]uint64    // answers by HTTP status code
	Errors    map[string]uint64 // requests that got no answer, by reason
	Bytes     int64             // response bytes read
	Elapsed   time.Duration
	Requests  uint64 // requests sent (answered + failed)
	MaxActive int    // the most requests in flight at once
	Workers   int    // workers actually used
}

// Throughput is requests completed per second.
func (r *Result) Throughput() float64 {
	if r.Elapsed <= 0 {
		return 0
	}
	return float64(r.Requests) / r.Elapsed.Seconds()
}

func (c *Config) validate() error {
	if !strings.HasPrefix(c.URL, "http://") && !strings.HasPrefix(c.URL, "https://") {
		return fmt.Errorf("URL must start with http:// or https://, got %q", c.URL)
	}
	if c.Requests <= 0 && c.Duration <= 0 {
		return errors.New("give a number of requests (-n) or a duration (-z)")
	}
	if c.Concurrency <= 0 {
		c.Concurrency = 1
	}
	if c.Requests > 0 && c.Concurrency > c.Requests {
		c.Concurrency = c.Requests // no point in idle workers
	}
	if c.Method == "" {
		c.Method = http.MethodGet
	}
	if c.Timeout <= 0 {
		c.Timeout = 20 * time.Second
	}
	if c.QPS < 0 {
		return errors.New("qps can't be negative")
	}
	return nil
}

// NewClient returns an HTTP client tuned for load testing: enough idle
// connections are kept open for every worker to reuse its own, so the test
// measures the server and not the cost of opening a TCP connection each
// time.
func NewClient(cfg Config) *http.Client {
	tr := http.DefaultTransport.(*http.Transport).Clone()
	tr.MaxIdleConns = cfg.Concurrency * 2
	tr.MaxIdleConnsPerHost = cfg.Concurrency * 2
	return &http.Client{
		Transport: tr,
		Timeout:   cfg.Timeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse // measure the redirect itself, don't follow it
		},
	}
}

// Run performs the load test. Cancelling ctx stops it early; the result
// then covers what was done so far.
func Run(ctx context.Context, cfg Config, client *http.Client) (*Result, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if client == nil {
		client = NewClient(cfg)
	}
	if cfg.Duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, cfg.Duration)
		defer cancel()
	}

	// Jobs are handed out on a channel. A separate goroutine decides when
	// each job may start: immediately, or paced by a ticker for -qps.
	jobs := make(chan struct{})
	go func() {
		defer close(jobs)
		var tick <-chan time.Time
		if cfg.QPS > 0 {
			t := time.NewTicker(time.Duration(float64(time.Second) / cfg.QPS))
			defer t.Stop()
			tick = t.C
		}
		for sent := 0; cfg.Requests == 0 || sent < cfg.Requests; sent++ {
			if tick != nil {
				select {
				case <-tick:
				case <-ctx.Done():
					return
				}
			}
			select {
			case jobs <- struct{}{}:
			case <-ctx.Done():
				return
			}
		}
	}()

	var (
		mu       sync.Mutex
		active   int
		total    = &Result{Statuses: map[int]uint64{}, Errors: map[string]uint64{}, Workers: cfg.Concurrency}
		wg       sync.WaitGroup
		start    = time.Now()
		trackMax = func(delta int) {
			mu.Lock()
			active += delta
			total.MaxActive = max(total.MaxActive, active)
			mu.Unlock()
		}
	)
	for w := 0; w < cfg.Concurrency; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			// Each worker counts into its own Result, so the hot path needs
			// no lock; the results are merged when the worker finishes.
			own := &Result{Statuses: map[int]uint64{}, Errors: map[string]uint64{}}
			for range jobs {
				trackMax(1)
				status, n, latency, err := once(ctx, client, cfg)
				trackMax(-1)
				if err != nil && ctx.Err() != nil {
					break // the run was stopped mid-request: don't count it
				}
				own.Requests++
				if err != nil {
					own.Errors[classify(err)]++
					continue
				}
				own.Statuses[status]++
				own.Bytes += n
				own.Latency.Record(latency)
			}
			mu.Lock()
			total.merge(own)
			mu.Unlock()
		}()
	}
	wg.Wait()
	total.Elapsed = time.Since(start)
	return total, nil
}

func (r *Result) merge(o *Result) {
	r.Latency.Merge(&o.Latency)
	for k, v := range o.Statuses {
		r.Statuses[k] += v
	}
	for k, v := range o.Errors {
		r.Errors[k] += v
	}
	r.Bytes += o.Bytes
	r.Requests += o.Requests
}

// once sends one request and reads the whole response, timing both.
func once(ctx context.Context, client *http.Client, cfg Config) (status int, n int64, latency time.Duration, err error) {
	req, err := http.NewRequestWithContext(ctx, cfg.Method, cfg.URL, bytes.NewReader(cfg.Body))
	if err != nil {
		return 0, 0, 0, err
	}
	for k, vs := range cfg.Headers {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	if h := cfg.Headers.Get("Host"); h != "" {
		req.Host = h
	}
	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return 0, 0, 0, err
	}
	// Read the body to the end: the request isn't finished until it has
	// arrived, and an unread body stops the connection being reused.
	n, err = io.Copy(io.Discard, resp.Body)
	resp.Body.Close()
	latency = time.Since(start)
	if err != nil {
		return 0, n, 0, err
	}
	return resp.StatusCode, n, latency, nil
}

// classify turns an error into a short, stable reason, so thousands of
// failures group into a few lines of the report.
func classify(err error) string {
	var netErr net.Error
	switch {
	case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()):
		return "timeout"
	case strings.Contains(err.Error(), "connection refused"):
		return "connection refused"
	case strings.Contains(err.Error(), "connection reset"):
		return "connection reset"
	case strings.Contains(err.Error(), "no such host"):
		return "unknown host"
	case strings.Contains(err.Error(), "EOF"):
		return "server closed the connection"
	}
	return err.Error()
}

// SortedStatuses lists status codes in order, for stable output.
func (r *Result) SortedStatuses() []int {
	codes := make([]int, 0, len(r.Statuses))
	for c := range r.Statuses {
		codes = append(codes, c)
	}
	sort.Ints(codes)
	return codes
}
