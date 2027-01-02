package main

import (
	"bufio"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// When MINIDNS_RUN_MAIN is set, the test binary acts as the real command.
// That lets the tests run minidns without building it separately.
func TestMain(m *testing.M) {
	if os.Getenv("MINIDNS_RUN_MAIN") == "1" {
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func command(args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], args...)
	cmd.Env = append(os.Environ(), "MINIDNS_RUN_MAIN=1")
	cmd.Dir = "../.."
	return cmd
}

func run(t *testing.T, args ...string) (string, string, int) {
	t.Helper()
	var out, errOut strings.Builder
	cmd := command(args...)
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	code := 0
	if e, ok := err.(*exec.ExitError); ok {
		code = e.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return out.String(), errOut.String(), code
}

func TestServeAndQuery(t *testing.T) {
	srv := command("serve", "-addr", "127.0.0.1:0", "testdata/example.zone")
	stderr, _ := srv.StderrPipe()
	if err := srv.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { srv.Process.Kill(); srv.Wait() }()
	// Wait for "listening on ADDR (udp and tcp)".
	lines := bufio.NewScanner(stderr)
	addr := ""
	deadline := time.After(10 * time.Second)
	found := make(chan string)
	go func() {
		for lines.Scan() {
			if rest, ok := strings.CutPrefix(lines.Text(), "listening on "); ok {
				found <- strings.Fields(rest)[0]
				break
			}
		}
		for lines.Scan() { // keep draining the log
		}
	}()
	select {
	case addr = <-found:
	case <-deadline:
		t.Fatal("server didn't start")
	}

	out, _, code := run(t, "query", "-server", addr, "docs.example.com")
	if code != 0 || !strings.Contains(out, "status: NOERROR") || !strings.Contains(out, "www.example.com.\t300\tIN\tA\t192.0.2.11") ||
		!strings.Contains(out, "(UDP)") {
		t.Errorf("query docs:\n%s", out)
	}
	out, _, _ = run(t, "query", "-server", addr, "-tcp", "nope.example.com", "mx")
	if !strings.Contains(out, "status: NXDOMAIN") || !strings.Contains(out, "(TCP)") {
		t.Errorf("query nope:\n%s", out)
	}
	out, _, _ = run(t, "query", "-server", addr, "-dump", "www.example.com", "aaaa")
	if !strings.Contains(out, ";; query, 33 bytes:") || !strings.Contains(out, "type AAAA, class IN") ||
		!strings.Contains(out, "(ends with a pointer to offset 12)") {
		t.Errorf("query -dump:\n%s", out)
	}
	if _, errOut, code := run(t, "query", "-server", addr, "www.example.com", "BOGUS"); code != 1 || !strings.Contains(errOut, "unknown type") {
		t.Errorf("bad type: %d %s", code, errOut)
	}
}

func TestCheckDecodeAndUsage(t *testing.T) {
	out, errOut, code := run(t, "check", "testdata/example.zone")
	if code != 0 || !strings.Contains(errOut, "example.com.: 22 records, OK") || strings.Count(out, "\n") != 22 {
		t.Errorf("check: %d %s", code, errOut)
	}
	bad := t.TempDir() + "/bad.zone"
	os.WriteFile(bad, []byte("@ SOA a b 1 2 3 4 5\n"), 0o644)
	if _, errOut, code := run(t, "check", "-origin", "x.test", bad); code != 1 || !strings.Contains(errOut, "at least one NS") {
		t.Errorf("check bad zone: %d %s", code, errOut)
	}
	// The query for example.com A, as hex.
	out, _, code = run(t, "decode", "abcd 0100 0001 0000 0000 0000 076578616d706c6503636f6d00 0001 0001")
	if code != 0 || !strings.Contains(out, "ID 43981") || !strings.Contains(out, ";example.com.\t\tIN\tA") {
		t.Errorf("decode:\n%s", out)
	}
	if _, errOut, code := run(t, "decode", "zz"); code != 1 || !strings.Contains(errOut, "not hex") {
		t.Errorf("decode bad hex: %d %s", code, errOut)
	}
	if _, _, code := run(t); code != 2 {
		t.Errorf("no args: exit %d", code)
	}
	if _, _, code := run(t, "frobnicate"); code != 2 {
		t.Errorf("unknown command: exit %d", code)
	}
}
