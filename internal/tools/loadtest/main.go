// Command loadtest measures end-to-end HTTP throughput of a Golara hello
// world against a raw net/http hello world on the same machine, the Phase 2
// exit criterion: Golara must reach at least 90% of raw net/http.
//
// Usage:
//
//	go run ./internal/tools/loadtest compare [-cores 1] [-rounds 3] [-d 5s] [-c 128] [-min 0.90]
//
// compare builds nothing: it re-executes its own binary as the servers and
// the load generator. Each server runs with GOMAXPROCS=cores. On Linux, when
// taskset is available, the servers are pinned to the first cores and the
// load generator to the remaining ones, so the generator does not steal
// server CPU. Elsewhere the numbers are indicative only. Run it inside a
// golang:1.27 container for comparable results.
//
// The rounds alternate raw and Golara and the median of each is compared.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	stdhttp "net/http"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/samehelhawary/golara-framework/foundation"
	"github.com/samehelhawary/golara-framework/http"
	"github.com/samehelhawary/golara-framework/routing"
)

const body = "Hello, World!"

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: loadtest compare|serve|load [flags]")
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "serve":
		err = serve(os.Args[2:])
	case "load":
		err = load(os.Args[2:])
	case "compare":
		err = compare(os.Args[2:])
	default:
		err = fmt.Errorf("unknown mode %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "loadtest:", err)
		os.Exit(1)
	}
}

// serve runs one server: "raw" or "golara".
func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	kind := fs.String("kind", "raw", "raw or golara")
	addr := fs.String("addr", "127.0.0.1:0", "listen address")
	if err := fs.Parse(args); err != nil {
		return err
	}
	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		return err
	}
	// The parent reads the chosen address from the first line of stdout.
	fmt.Println(ln.Addr().String())

	var h stdhttp.Handler
	switch *kind {
	case "raw":
		mux := stdhttp.NewServeMux()
		mux.HandleFunc("GET /", func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(200)
			_, _ = io.WriteString(w, body)
		})
		h = mux
	case "golara":
		dir, err := os.MkdirTemp("", "golara-loadtest")
		if err != nil {
			return err
		}
		defer os.RemoveAll(dir)
		app, err := foundation.Configure(foundation.UseBasePath(dir)).
			WithRouting(func(r *routing.Router) {
				r.Get("/", func(c *http.Ctx) error { return c.String(200, body) })
			}).Create()
		if err != nil {
			return err
		}
		h = app.Handler()
	default:
		return fmt.Errorf("unknown server kind %q", *kind)
	}
	// Both servers use the same plain http.Server, so only the handler differs.
	return (&stdhttp.Server{Handler: h}).Serve(ln)
}

// load runs a keep-alive HTTP/1.1 load generator and prints requests per
// second. Each connection sends one request and reads the whole response,
// in a loop.
func load(args []string) error {
	fs := flag.NewFlagSet("load", flag.ContinueOnError)
	addr := fs.String("addr", "", "server address")
	conns := fs.Int("c", 128, "connections")
	dur := fs.Duration("d", 5*time.Second, "duration")
	if err := fs.Parse(args); err != nil {
		return err
	}
	req := []byte("GET / HTTP/1.1\r\nHost: localhost\r\n\r\n")
	var n, failures atomic.Int64
	deadline := time.Now().Add(*dur)
	var wg sync.WaitGroup
	for range *conns {
		wg.Go(func() {
			c, err := net.Dial("tcp", *addr)
			if err != nil {
				failures.Add(1)
				return
			}
			defer c.Close()
			br := bufio.NewReader(c)
			for time.Now().Before(deadline) {
				if _, err := c.Write(req); err != nil {
					failures.Add(1)
					return
				}
				resp, err := stdhttp.ReadResponse(br, nil)
				if err != nil {
					failures.Add(1)
					return
				}
				_, _ = io.Copy(io.Discard, resp.Body)
				_ = resp.Body.Close()
				if resp.StatusCode != 200 {
					failures.Add(1)
					continue
				}
				n.Add(1)
			}
		})
	}
	wg.Wait()
	if f := failures.Load(); f > 0 {
		return fmt.Errorf("%d failed requests", f)
	}
	fmt.Printf("%.0f\n", float64(n.Load())/dur.Seconds())
	return nil
}

// compare runs both servers and the load generator and reports the ratio.
func compare(args []string) error {
	fs := flag.NewFlagSet("compare", flag.ContinueOnError)
	cores := fs.Int("cores", 1, "GOMAXPROCS (and pinned CPUs on Linux) for each server")
	rounds := fs.Int("rounds", 3, "rounds per server; the median is used")
	dur := fs.Duration("d", 5*time.Second, "duration of each round")
	conns := fs.Int("c", 128, "load generator connections")
	minRatio := fs.Float64("min", 0.90, "fail when golara/raw is below this")
	if err := fs.Parse(args); err != nil {
		return err
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}
	pin := runtime.GOOS == "linux" && hasTaskset() && runtime.NumCPU() >= *cores*2+2
	serverCPUs := func(i int) string { // raw on the first block, golara on the second
		first := i * *cores
		return fmt.Sprintf("%d-%d", first, first+*cores-1)
	}
	loadCPUs := fmt.Sprintf("%d-%d", 2**cores, runtime.NumCPU()-1)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	addrs := map[string]string{}
	for i, kind := range []string{"raw", "golara"} {
		cmd := command(ctx, pin, serverCPUs(i), self, "serve", "-kind", kind)
		cmd.Env = append(os.Environ(), "GOMAXPROCS="+strconv.Itoa(*cores))
		cmd.Stderr = os.Stderr
		out, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		if err := cmd.Start(); err != nil {
			return err
		}
		line, err := bufio.NewReader(out).ReadString('\n')
		if err != nil {
			return fmt.Errorf("%s server did not start: %w", kind, err)
		}
		addrs[kind] = strings.TrimSpace(line)
	}

	mode := "pinned with taskset"
	if !pin {
		mode = "NOT pinned (indicative only; run on Linux with taskset for stable numbers)"
	}
	fmt.Printf("servers: GOMAXPROCS=%d, %s; %d rounds x %s, %d connections\n", *cores, mode, *rounds, *dur, *conns)

	results := map[string][]float64{}
	for r := 1; r <= *rounds; r++ {
		for _, kind := range []string{"raw", "golara"} {
			cmd := command(ctx, pin, loadCPUs, self, "load", "-addr", addrs[kind],
				"-c", strconv.Itoa(*conns), "-d", dur.String())
			cmd.Stderr = os.Stderr
			out, err := cmd.Output()
			if err != nil {
				return fmt.Errorf("load against %s: %w", kind, err)
			}
			rps, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
			if err != nil {
				return err
			}
			results[kind] = append(results[kind], rps)
			fmt.Printf("  round %d %-6s %8.0f req/s\n", r, kind, rps)
		}
	}

	raw, gol := median(results["raw"]), median(results["golara"])
	ratio := gol / raw
	fmt.Printf("median: raw net/http %.0f req/s, golara %.0f req/s, ratio %.1f%% (minimum %.0f%%)\n",
		raw, gol, ratio*100, *minRatio*100)
	if ratio < *minRatio {
		return errors.New("golara is below the minimum ratio of raw net/http throughput")
	}
	return nil
}

func command(ctx context.Context, pin bool, cpus, name string, args ...string) *exec.Cmd {
	if pin {
		return exec.CommandContext(ctx, "taskset", append([]string{"-c", cpus, name}, args...)...)
	}
	return exec.CommandContext(ctx, name, args...)
}

func hasTaskset() bool {
	_, err := exec.LookPath("taskset")
	return err == nil
}

func median(xs []float64) float64 {
	s := slices.Clone(xs)
	slices.Sort(s)
	if len(s) == 0 {
		return 0
	}
	if len(s)%2 == 1 {
		return s[len(s)/2]
	}
	return (s[len(s)/2-1] + s[len(s)/2]) / 2
}
