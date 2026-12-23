package volley

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// WriteReport prints a human-readable summary.
func WriteReport(w io.Writer, cfg Config, r *Result) {
	answered := r.Latency.Count()
	fmt.Fprintf(w, "%d requests in %s, %d workers", r.Requests, round(r.Elapsed), r.Workers)
	if cfg.QPS > 0 {
		fmt.Fprintf(w, ", limited to %g/s", cfg.QPS)
	}
	fmt.Fprintf(w, "\n%.1f requests/second, %s received\n\n", r.Throughput(), humanBytes(r.Bytes))

	if answered > 0 {
		h := &r.Latency
		fmt.Fprintln(w, "Latency")
		fmt.Fprintf(w, "  fastest %-9s mean %-9s slowest %s\n", round(h.Min()), round(h.Mean()), round(h.Max()))
		fmt.Fprintf(w, "  p50 %-9s p90 %-9s p95 %-9s p99 %s\n\n", round(h.Percentile(50)), round(h.Percentile(90)),
			round(h.Percentile(95)), round(h.Percentile(99)))
		bars := h.Bars(10)
		var most uint64
		for _, b := range bars {
			most = max(most, b.Count)
		}
		fmt.Fprintln(w, "Distribution")
		for _, b := range bars {
			n := int(b.Count * 40 / most)
			if b.Count > 0 && n == 0 {
				n = 1 // a non-empty range always gets a mark
			}
			fmt.Fprintf(w, "  %9s  %-40s %d\n", round(b.To), strings.Repeat("■", n), b.Count)
		}
		fmt.Fprintln(w)
	}

	fmt.Fprintln(w, "Responses")
	for _, code := range r.SortedStatuses() {
		fmt.Fprintf(w, "  %d  %d\n", code, r.Statuses[code])
	}
	if len(r.Errors) > 0 {
		reasons := make([]string, 0, len(r.Errors))
		for k := range r.Errors {
			reasons = append(reasons, k)
		}
		sort.Slice(reasons, func(i, j int) bool { return r.Errors[reasons[i]] > r.Errors[reasons[j]] })
		fmt.Fprintln(w, "\nErrors (no response)")
		for _, k := range reasons {
			fmt.Fprintf(w, "  %d  %s\n", r.Errors[k], k)
		}
	}
}

// Summary is the machine-readable form of a result (for -json).
type Summary struct {
	Requests     uint64            `json:"requests"`
	ElapsedMs    float64           `json:"elapsed_ms"`
	RequestsPerS float64           `json:"requests_per_second"`
	Bytes        int64             `json:"bytes"`
	LatencyMs    map[string]any    `json:"latency_ms"`
	Statuses     map[string]uint64 `json:"statuses"`
	Errors       map[string]uint64 `json:"errors"`
}

func WriteJSON(w io.Writer, r *Result) error {
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
	h := &r.Latency
	s := Summary{
		Requests: r.Requests, ElapsedMs: ms(r.Elapsed), RequestsPerS: r.Throughput(), Bytes: r.Bytes,
		LatencyMs: map[string]any{
			"min": ms(h.Min()), "mean": ms(h.Mean()), "max": ms(h.Max()),
			"p50": ms(h.Percentile(50)), "p90": ms(h.Percentile(90)), "p95": ms(h.Percentile(95)), "p99": ms(h.Percentile(99)),
		},
		Statuses: map[string]uint64{}, Errors: r.Errors,
	}
	for code, n := range r.Statuses {
		s.Statuses[fmt.Sprint(code)] = n
	}
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(s)
}

// round shortens a duration for display: 12.345678ms → 12.35ms.
func round(d time.Duration) time.Duration {
	switch {
	case d >= time.Second:
		return d.Round(10 * time.Millisecond)
	case d >= time.Millisecond:
		return d.Round(10 * time.Microsecond)
	default:
		return d.Round(time.Microsecond)
	}
}

func humanBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	case n >= 1<<10:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	}
	return fmt.Sprintf("%d B", n)
}
