// Command volley load-tests an HTTP endpoint.
//
//	volley -n 1000 -c 50 https://example.com/
//	volley -z 30s -c 20 -qps 100 https://example.com/api/health
package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"strings"

	"github.com/Sumitrcs/volley"
)

type headerFlags http.Header

func (h headerFlags) String() string { return "" }

func (h headerFlags) Set(v string) error {
	name, value, ok := strings.Cut(v, ":")
	if !ok {
		return fmt.Errorf("header must look like \"Name: value\", got %q", v)
	}
	http.Header(h).Add(strings.TrimSpace(name), strings.TrimSpace(value))
	return nil
}

func main() {
	var cfg volley.Config
	headers := headerFlags{}
	var body string
	var asJSON bool
	flag.IntVar(&cfg.Requests, "n", 200, "number of requests (0 with -z: as many as fit)")
	flag.IntVar(&cfg.Concurrency, "c", 10, "concurrent workers")
	flag.DurationVar(&cfg.Duration, "z", 0, "run for this long instead, e.g. 30s (with -n 0)")
	flag.Float64Var(&cfg.QPS, "qps", 0, "limit to this many requests per second overall")
	flag.DurationVar(&cfg.Timeout, "t", 0, "timeout per request (default 20s)")
	flag.StringVar(&cfg.Method, "m", "GET", "HTTP method")
	flag.StringVar(&body, "d", "", "request body")
	flag.Var(headers, "H", "header, e.g. -H \"Authorization: Bearer xyz\" (repeatable)")
	flag.BoolVar(&asJSON, "json", false, "print the result as JSON")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: volley [options] URL")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	cfg.URL = flag.Arg(0)
	cfg.Headers = http.Header(headers)
	cfg.Body = []byte(body)
	if cfg.Duration > 0 && !isSet("n") {
		cfg.Requests = 0 // -z alone means "for this long", not "200 requests or this long"
	}

	// Ctrl-C stops the test and still prints what was measured so far.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	res, err := volley.Run(ctx, cfg, nil)
	if err != nil {
		fmt.Fprintln(os.Stderr, "volley:", err)
		os.Exit(2)
	}
	if asJSON {
		volley.WriteJSON(os.Stdout, res)
	} else {
		volley.WriteReport(os.Stdout, cfg, res)
	}
	if len(res.Errors) > 0 {
		os.Exit(1)
	}
}

func isSet(name string) bool {
	set := false
	flag.Visit(func(f *flag.Flag) { set = set || f.Name == name })
	return set
}
