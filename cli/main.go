// lbench: load tests the laravel-php-go-rust-bench applications one after another and writes a comparison report.
//
//	lbench run   --app php=https://… --app go=https://… --app rust=https://… --control https://… --token …
//	lbench check (same flags): only the correctness check (do all apps return the same data?)
//	lbench reset --control https://… --token …: undo what earlier runs wrote
//
// See ../README.md for the flags and what is measured.
package main

import (
	"crypto/x509"
	"errors"
	"flag"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
)

type appFlag []App

func (a *appFlag) String() string { return fmt.Sprint(*a) }

func (a *appFlag) Set(v string) error {
	name, url, ok := strings.Cut(v, "=")
	if !ok || name == "" || !strings.HasPrefix(url, "http") {
		return errors.New("use name=https://host (for example php=https://bench-php.example.com)")
	}
	*a = append(*a, App{Name: name, URL: strings.TrimRight(url, "/")})
	return nil
}

func usage() {
	fmt.Fprint(os.Stderr, `lbench: benchmark the laravel-php-go-rust-bench applications

Usage:
  lbench run   [flags]   reset → check → warm up → every scenario, for each app in turn; writes a report
  lbench check [flags]   only check that all apps answer the same data
  lbench reset [flags]   only undo what earlier runs wrote

Flags (also from the environment: BENCH_APPS="php=…,go=…,rust=…", BENCH_CONTROL, BENCH_TOKEN, BENCH_PAYMENTS, BENCH_AGENT):
`)
	flag.PrintDefaults()
}

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	command := os.Args[1]
	fs := flag.NewFlagSet(command, flag.ExitOnError)
	var apps appFlag
	fs.Var(&apps, "app", "an application to test, name=URL (repeat; order = run order)")
	control := fs.String("control", os.Getenv("BENCH_CONTROL"), "base URL of the app serving /bench/* (the PHP app)")
	token := fs.String("token", os.Getenv("BENCH_TOKEN"), "the BENCH_TOKEN of the control app")
	duration := fs.Duration("duration", 30*time.Second, "how long each scenario runs per app")
	warmup := fs.Duration("warmup", 15*time.Second, "mixed traffic before measuring, per app (not recorded)")
	concurrency := fs.Int("concurrency", 32, "concurrent clients (closed loop: each sends its next request when the last one answers)")
	scenarios := fs.String("scenarios", "all", "comma-separated scenario names, or all ("+strings.Join(scenarioNames(), ",")+")")
	out := fs.String("out", "results", "directory for the report (a timestamped folder is created inside)")
	skipReset := fs.Bool("skip-reset", false, "do not reset the data before each app (not comparable!)")
	http2 := fs.Bool("http2", false, "allow HTTP/2 (default: HTTP/1.1 with keep-alive, one connection per client)")
	timeout := fs.Duration("timeout", 30*time.Second, "per-request timeout (a timeout counts as an error)")
	runs := fs.Int("runs", 1, "how often to repeat everything; each run starts with another app, and the report shows the median and the spread")
	rate := fs.Int("rate", 0, "send this many requests per second instead of as many as possible (--concurrency is then the most at once)")
	steady := fs.Int("steady", 200, "requests per second of the steady scenarios (fast pages next to slow requests)")
	payments := fs.String("payments", os.Getenv("BENCH_PAYMENTS"), "address to play the payment service on, such as 10.0.0.20:9400: every app's PAYMENTS_URL")
	agentURL := fs.String("agent", os.Getenv("BENCH_AGENT"), "URL of deploy/agent.py on the application server, to record memory and CPU")
	solo := fs.Bool("one-at-a-time", false, "run only the application under test; the agent stops the others (for a server too small for all of them)")
	connect := fs.String("connect", os.Getenv("BENCH_CONNECT"), "connect to this address whatever the host names in the URLs resolve to, such as the server's private one")
	ca := fs.String("ca", os.Getenv("BENCH_CA"), "file with certificate authorities to trust besides the system's")
	seed := fs.Uint64("seed", 42, "seed for the request mix (the same seed = the same requests for every app)")
	fs.Usage = usage
	if err := fs.Parse(os.Args[2:]); err != nil {
		os.Exit(2)
	}
	if len(apps) == 0 {
		for _, pair := range strings.Split(os.Getenv("BENCH_APPS"), ",") {
			if strings.TrimSpace(pair) != "" {
				if err := apps.Set(strings.TrimSpace(pair)); err != nil {
					fail(err)
				}
			}
		}
	}

	cfg := Config{
		Apps: apps, Control: strings.TrimRight(*control, "/"), Token: *token, Duration: *duration, Warmup: *warmup,
		Concurrency: *concurrency, Out: *out, SkipReset: *skipReset, HTTP2: *http2, Timeout: *timeout, Seed: *seed,
		Runs: max(1, *runs), Rate: max(0, *rate), Steady: max(1, *steady), Agent: *agentURL,
	}
	cfg.Solo, cfg.Connect, cfg.StartWait = *solo, *connect, time.Minute
	if *ca != "" {
		pem, err := os.ReadFile(*ca)
		if err != nil {
			fail(err)
		}
		if cfg.Roots, err = x509.SystemCertPool(); err != nil {
			fail(err)
		}
		need(cfg.Roots.AppendCertsFromPEM(pem), "--ca: no certificate in "+*ca)
	}
	need(!cfg.Solo || cfg.Agent != "" && cfg.Token != "", "--one-at-a-time needs --agent and --token")
	selected, err := pickScenarios(*scenarios)
	if err != nil {
		fail(err)
	}
	cfg.Scenarios = selected
	if *payments != "" && command != "reset" {
		if cfg.Payments, err = startPayments(*payments); err != nil {
			fail(err)
		}
	}

	switch command {
	case "run":
		need(len(cfg.Apps) > 0, "give at least one --app name=URL")
		need(cfg.SkipReset || (cfg.Control != "" && cfg.Token != ""), "--control and --token are needed to reset the database (or --skip-reset)")
		need(cfg.Payments != nil || !slices.ContainsFunc(cfg.Scenarios, Scenario.needsPayments),
			"--payments is needed for "+strings.Join(paymentScenarios(), ", ")+" (or leave them out with --scenarios)")
		err = run(cfg)
	case "check":
		need(len(cfg.Apps) > 0, "give at least one --app name=URL")
		_, err = check(cfg, newClient(cfg))
	case "reset":
		need(cfg.Control != "" && cfg.Token != "", "--control and --token are needed")
		err = reset(cfg, newClient(cfg))
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fail(err)
	}
}

func paymentScenarios() []string {
	var out []string
	for _, sc := range allScenarios {
		if sc.needsPayments() {
			out = append(out, sc.Name)
		}
	}
	return out
}

func need(ok bool, message string) {
	if !ok {
		fail(errors.New(message))
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "lbench:", err)
	os.Exit(1)
}
