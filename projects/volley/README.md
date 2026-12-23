# volley

[![CI](https://github.com/Sumitrcs/volley/actions/workflows/ci.yml/badge.svg)](https://github.com/Sumitrcs/volley/actions/workflows/ci.yml) ![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)

**An HTTP load tester in Go, one binary with no dependencies.** It sends many requests from many workers at once and tells you how fast and how reliably your server answered: throughput, latency percentiles (p50, p90, p99), a distribution chart, status codes and grouped errors.
It's in the same family as `hey`, `ab` and `wrk`, written to be read: about 600 lines of code plus tests.

```text
$ volley -n 2000 -c 50 http://127.0.0.1:8090/api/products
2000 requests in 625.06ms, 50 workers
3199.7 requests/second, 92.9 KiB received

Latency
  fastest 5.07ms    mean 14ms      slowest 95.67ms
  p50 10.24ms   p90 14.46ms   p95 16.64ms   p99 94.21ms

Distribution
    14.13ms  ■■■■■■■■■■■■■■■■■■■■■■■■■■■■■■■■■■■■■■■■ 1705
    23.19ms  ■■■■                                     195
    32.25ms                                           0
    41.31ms                                           0
    50.37ms                                           0
    59.43ms                                           0
    68.49ms                                           0
    77.55ms                                           0
    86.61ms  ■                                        5
    95.67ms  ■■                                       95

Responses
  200  1982
  503  18
```

That's a real run against a small test server that usually answers in 5–15 ms, is slow about 5% of the time, and returns 503 about 1% of the time. The p99 and the bump at the right of the chart show the slow tail that an average would hide (the mean is just 14 ms).

## Use it

```bash
go install github.com/Sumitrcs/volley/cmd/volley@latest

volley -n 1000 -c 50 https://staging.example.com/              # 1000 requests, 50 at a time
volley -z 30s -c 20 https://staging.example.com/api/health      # for 30 seconds
volley -z 1m -c 10 -qps 100 https://staging.example.com/        # a steady 100 requests per second
volley -n 200 -m POST -H "Content-Type: application/json" -d '{"q":"rice"}' https://staging.example.com/search
volley -n 500 -json https://staging.example.com/ > result.json  # for scripts and CI
```

| Flag | Meaning |
|---|---|
| `-n` | total requests (default 200) |
| `-c` | concurrent workers (default 10) |
| `-z` | run for a duration instead, e.g. `30s` |
| `-qps` | limit to this many requests per second overall |
| `-t` | timeout per request (default 20s) |
| `-m`, `-H`, `-d` | method, headers (repeatable), body |
| `-json` | machine-readable output |

Ctrl-C stops early and still prints what was measured. The exit status is 1 if any request got no response at all.

**Only load-test servers you own or have permission to test.** A load test is indistinguishable from an attack to the people running the server.

## How it works

```text
volley.go     workers, pacing, timing one request, classifying errors
histogram.go  latency recording in constant memory, percentiles
report.go     the text and JSON reports
```

### 1. Workers and a job channel

`-c 50` starts 50 goroutines. They all read from one channel; each value on it means "send one request". Another goroutine feeds the channel, `-n` times or until the `-z` deadline. Because the channel has no buffer, a job is handed out only when a worker is free. That's how the number of requests in flight never goes above `-c`. The tests check this from the server's side too: it counts requests in flight and must never see more than 10 with `-c 10`.

```go
for range jobs {                          // each worker
    status, n, latency, err := once(ctx, client, cfg)
    ...
}
```

### 2. Pacing with `-qps`

Without `-qps`, workers go as fast as the server allows. That finds the maximum throughput but isn't how real traffic arrives. With `-qps 100`, the feeder waits for a `time.Ticker` firing every 10 ms before handing out each job, so requests start at a steady rate whatever the latency.

### 3. Timing a request properly

The clock starts just before the request is sent, and stops only after the **whole response body has been read**. A server that sends headers quickly and then trickles the body is slow, and the test should show it. Reading the body to the end also lets Go reuse the connection. The HTTP client keeps enough idle connections for every worker, so the test measures the server, not the cost of TCP and TLS handshakes on every request.

### 4. Percentiles in constant memory

The average is a poor summary of latency: one 10-second request among a thousand 10 ms ones barely moves it, but that user waited 10 seconds. **Percentiles** are better. p99 = 95 ms means 99% of requests took 95 ms or less.

The exact way is to keep every latency, sort them and pick the 99th percent, but a long test can make millions of requests. So volley uses a **log-linear histogram**, the idea behind HdrHistogram:

```text
each power of two is split into 64 equal buckets:

  1 ms ─┬─┬─┬─ ... ─┬─ 2 ms ─┬──┬──┬─ ... ─┬─ 4 ms ─┬───┬─── ...
        64 buckets           64 buckets            64 buckets
```

Bucket width grows with the value, so the error is always at most 1/64 ≈ 1.6% of the value, whether it's 1 ms or 10 s. The whole histogram is a fixed array of counters. Each worker keeps its own, so recording needs no locks, and they're merged at the end. The tests compare its percentiles with exact sorting on 20 random data sets with a long tail: always within 2%.

### 5. Errors are grouped

A failing server produces thousands of errors that differ only in port numbers or addresses. `classify` reduces them to a few reasons (`timeout`, `connection refused`, `connection reset`, `server closed the connection`, `unknown host`), so the report has one line per kind of problem. HTTP error statuses like 503 aren't errors here: the server did answer, so they're counted under Responses.

## How it's tested

There are 11 tests, run with the race detector, and five times in a row to check for flakiness. Most use real local HTTP servers (`httptest`):

- **Histogram:** buckets are contiguous and never wider than 1/64; percentiles are within 2% of exact sorting; merging works; an empty histogram is handled.
- **Running:** exact request and byte counts, peak concurrency seen by the server, a believable p50 for a 20 ms handler, and total time consistent with concurrency.
- **Modes:** `-qps` pacing (20 requests at 40/s take about half a second), `-z` duration mode, and Ctrl-C-style cancellation, where requests cut off by the stop don't count as errors.
- **Results:** mixed 503s, successes and timeouts are counted correctly; refused connections are grouped; method, headers and body arrive at the server; config is validated; and the text and JSON reports are complete.

## What you'll learn

- Go concurrency patterns: worker pools, unbuffered channels as a concurrency limit, tickers for rate limiting, `context` deadlines and cancellation
- Measuring latency correctly: what to time, why to read the body, connection reuse
- Why percentiles beat averages, and how a log-linear histogram gives them in constant memory with bounded error
- Lock-free recording with per-worker state merged at the end
- Testing concurrent and timing-dependent code without flakiness

## Try it yourself

1. **Coordinated omission.** With `-qps`, measure each request from when it *should* have started, not when a worker became free, so a server stall shows up fully. Read Gil Tene's talk "How NOT to Measure Latency" first.
2. **A live view.** Print requests per second and p99 every second while the test runs.
3. **Several URLs.** Read a file of URLs (or request templates) and spread the load across them.
4. **Ramp-up.** Increase concurrency from 1 to `-c` over the first N seconds, and report where latency starts to climb.
5. **Compare runs.** Save JSON results and add `volley compare before.json after.json` that shows what got faster or slower.

## License

MIT © Sumit ([@Sumitrcs](https://github.com/Sumitrcs))
