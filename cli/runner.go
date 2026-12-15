package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"math/rand/v2"
	"net"
	"net/http"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type App struct {
	Name      string `json:"name"`
	Framework string `json:"framework"` // as the application reports it, with its versions
	URL       string `json:"-"`         // never written down: reports get published
	version   string
}

type Config struct {
	Apps        []App
	Control     string
	Token       string
	Duration    time.Duration
	Warmup      time.Duration
	Concurrency int
	Scenarios   []Scenario
	Out         string
	SkipReset   bool
	HTTP2       bool
	Timeout     time.Duration
	Seed        uint64
	Runs        int
	Rate        int       // requests per second to send; 0 = as fast as the clients get answers
	Steady      int       // requests per second of the steady scenarios
	Payments    *Payments // the service the payment scenarios wait for; nil = not running
	Agent       string    // URL of the agent on the application server, for memory and CPU
	Solo        bool      // run the applications one at a time: the agent stops the others
	StartWait   time.Duration
	Connect     string         // connect to this address, whatever the URLs' host names resolve to
	Roots       *x509.CertPool // certificate authorities to trust; nil = the system's
}

// controlApp is the application that serves /bench/*.
func (c Config) controlApp() (App, error) {
	for _, app := range c.Apps {
		if app.URL == c.Control {
			return app, nil
		}
	}
	return App{}, errors.New("--one-at-a-time: --control has to be the URL of one of the applications")
}

const (
	manyClients   = 8    // how many times the clients a ManyClient scenario gets
	steadyClients = 2000 // the most requests a steady scenario has open at once
)

func newClient(cfg Config) *http.Client {
	idle := max(cfg.Concurrency*manyClients, steadyClients)
	transport := &http.Transport{
		Proxy:               http.ProxyFromEnvironment,
		MaxIdleConns:        idle,
		MaxIdleConnsPerHost: idle,
		MaxConnsPerHost:     0,
		IdleConnTimeout:     90 * time.Second,
		TLSHandshakeTimeout: 10 * time.Second,
		ForceAttemptHTTP2:   cfg.HTTP2,
		// Only some of the servers would compress, which is extra work for them.
		DisableCompression: true,
		TLSClientConfig:    &tls.Config{RootCAs: cfg.Roots},
	}
	if cfg.Connect != "" {
		dialer := &net.Dialer{Timeout: 10 * time.Second}
		transport.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
			_, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(cfg.Connect, port))
		}
	}
	if !cfg.HTTP2 {
		transport.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	}
	return &http.Client{
		Transport: transport,
		Timeout:   cfg.Timeout,
		// A 409 from Inertia carries a location; never follow redirects silently.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func send(ctx context.Context, client *http.Client, app App, req Request) (status int, body []byte, err error) {
	r, err := http.NewRequestWithContext(ctx, req.Method, app.URL+req.Path, req.bodyReader())
	if err != nil {
		return 0, nil, err
	}
	r.Header.Set("Accept", "text/html, application/json")
	r.Header.Set("User-Agent", "lbench/1")
	if req.Body != nil {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Accept", "application/json")
	}
	if req.Inertia {
		r.Header.Set("X-Inertia", "true")
		r.Header.Set("X-Inertia-Version", app.version)
		r.Header.Set("X-Requested-With", "XMLHttpRequest")
	}
	resp, err := client.Do(r)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	body, err = io.ReadAll(resp.Body)
	return resp.StatusCode, body, err
}

var pageScript = regexp.MustCompile(`(?s)<script data-page="app" type="application/json">(.*?)</script>`)
var pageAttr = regexp.MustCompile(`data-page="([^"]*)"`)

// identify reads the asset version (needed for X-Inertia-Version) and the framework from the app's HTML page.
func identify(client *http.Client, app *App) error {
	status, body, err := send(context.Background(), client, *app, Request{Method: http.MethodGet, Path: "/"})
	if err != nil {
		return fmt.Errorf("%s: %w", app.Name, err)
	}
	if status != 200 {
		return fmt.Errorf("%s: GET / answered %d", app.Name, status)
	}
	raw := ""
	if m := pageScript.FindSubmatch(body); m != nil {
		raw = string(m[1])
	} else if m := pageAttr.FindSubmatch(body); m != nil {
		raw = html.UnescapeString(string(m[1]))
	} else {
		return fmt.Errorf("%s: no Inertia page object in GET /", app.Name)
	}
	var page struct {
		Version string `json:"version"`
		Props   struct {
			App struct {
				Framework string `json:"framework"`
			} `json:"app"`
		} `json:"props"`
	}
	if err := json.Unmarshal([]byte(raw), &page); err != nil {
		return fmt.Errorf("%s: Inertia page object: %w", app.Name, err)
	}
	app.version, app.Framework = page.Version, page.Props.App.Framework
	return nil
}

var phpVersion = regexp.MustCompile(`PHP \d+\.\d+`)

// phpVersions answers the different PHP versions among the apps: more than one makes them incomparable.
func phpVersions(apps []App) []string {
	var out []string
	for _, app := range apps {
		if v := phpVersion.FindString(app.Framework); v != "" && !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	return out
}

// reset undoes what earlier runs wrote, through the control app, step by step; it generates the data first when missing.
func reset(cfg Config, client *http.Client) error {
	if cfg.Solo {
		app, err := cfg.controlApp()
		if err != nil {
			return err
		}
		if err := prepare(cfg, client, app); err != nil {
			return err
		}
	}
	var info struct {
		Seeded bool `json:"seeded"`
	}
	req, _ := http.NewRequest(http.MethodGet, cfg.Control+"/bench/info", nil)
	req.Header.Set("X-Bench-Token", cfg.Token)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("bench info: %w", err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Errorf("bench info: %s/bench/info answered %d (is BENCH_TOKEN right?)", cfg.Control, resp.StatusCode)
	}
	if err := json.Unmarshal(body, &info); err != nil {
		return fmt.Errorf("bench info: %w", err)
	}
	if !info.Seeded {
		fmt.Println("  the data is not seeded yet: generating it (a few minutes, once)")
		if err := steps(cfg, client, "seed"); err != nil {
			return err
		}
	}
	return steps(cfg, client, "reset")
}

// steps calls /bench/<kind>/step until it says done.
func steps(cfg Config, client *http.Client, kind string) error {
	started := time.Now()
	restart := true
	for {
		url := cfg.Control + "/bench/" + kind + "/step"
		if restart {
			url += "?restart=1"
		}
		req, _ := http.NewRequest(http.MethodPost, url, nil)
		req.Header.Set("X-Bench-Token", cfg.Token)
		req.Header.Set("Accept", "application/json")
		long := *client
		long.Timeout = 2 * time.Minute
		resp, err := long.Do(req)
		if err != nil {
			return fmt.Errorf("%s: %w", kind, err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 {
			return fmt.Errorf("%s: %s answered %d: %.200s", kind, url, resp.StatusCode, body)
		}
		var step struct {
			Done     bool    `json:"done"`
			Progress float64 `json:"progress"`
			Step     string  `json:"step"`
		}
		if err := json.Unmarshal(body, &step); err != nil {
			return fmt.Errorf("%s: %w", kind, err)
		}
		fmt.Printf("\r  %s %3.0f%%  %-40s", kind, step.Progress*100, step.Step)
		restart = false
		if step.Done {
			fmt.Printf("\r  %s done in %s%-40s\n", kind, time.Since(started).Round(time.Second), "")
			return nil
		}
	}
}

// check compares the answers of every app to the first one's; differences are listed, not fatal.
// Every app answers all reads before any of them writes, so it does not matter whether they run at the same time.
func check(cfg Config, client *http.Client) ([]string, error) {
	var problems []string
	wants := make([]any, len(checkRequests))
	checked := 0
	for _, writes := range []bool{false, true} {
		for i := range cfg.Apps {
			app := &cfg.Apps[i]
			if err := prepare(cfg, client, *app); err != nil {
				return nil, err
			}
			if !writes {
				if err := identify(client, app); err != nil {
					return nil, err
				}
				fmt.Printf("  %-10s %s\n", app.Name, app.Framework)
			}
			for n, req := range checkRequests {
				if (req.Expect == http.StatusCreated) != writes || (cfg.Payments == nil && strings.HasPrefix(req.Path, "/api/payments/")) {
					continue
				}
				if i == 0 {
					checked++
				}
				got, err := answer(client, *app, req)
				if err != nil {
					problems = append(problems, fmt.Sprintf("%s %s %s: %v", app.Name, req.Method, req.Path, err))
				} else if i == 0 {
					wants[n] = got
				} else if wants[n] != nil && !reflect.DeepEqual(wants[n], got) {
					problems = append(problems, fmt.Sprintf("%s %s %s: differs from %s: %s", app.Name, req.Method, req.Path, cfg.Apps[0].Name, firstDifference(wants[n], got, "")))
				}
			}
		}
	}
	if v := phpVersions(cfg.Apps); len(v) > 1 {
		problems = append(problems, "the PHP applications run different versions: "+strings.Join(v, " and "))
	}
	if len(problems) == 0 {
		fmt.Printf("  check: all %d apps return the same data for %d requests\n", len(cfg.Apps), checked)
	} else {
		fmt.Printf("  check: %d problem(s)\n", len(problems))
		for _, p := range problems {
			fmt.Println("   -", p)
		}
	}
	return problems, nil
}

// answer sends one request of the check and returns what to compare: nil for an expected error, the order as stored
// for a new order.
func answer(client *http.Client, app App, req Request) (any, error) {
	status, body, err := send(context.Background(), client, app, req)
	if err != nil {
		return nil, err
	}
	if status != req.Expect {
		return nil, fmt.Errorf("status %d, want %d", status, req.Expect)
	}
	if status >= 400 {
		return nil, nil // error bodies are not compared
	}
	if status == http.StatusCreated {
		if body, err = readBack(client, app, body); err != nil {
			return nil, err
		}
	}
	return normalised(body)
}

// readBack fetches the page of an order an app just created, without its id (each app creates its own).
func readBack(client *http.Client, app App, created []byte) ([]byte, error) {
	var answer struct {
		ID    int `json:"id"`
		Total int `json:"total_cents"`
	}
	if err := json.Unmarshal(created, &answer); err != nil {
		return nil, err
	}
	status, body, err := send(context.Background(), client, app, page(fmt.Sprintf("/orders/%d", answer.ID)))
	if err != nil {
		return nil, err
	}
	var stored struct {
		Props struct {
			Order map[string]any `json:"order"`
		} `json:"props"`
	}
	if err := json.Unmarshal(body, &stored); err != nil || status != 200 {
		return nil, fmt.Errorf("the created order %d answered %d", answer.ID, status)
	}
	delete(stored.Props.Order, "id")
	stored.Props.Order["answered_total"] = answer.Total
	return json.Marshal(stored.Props.Order)
}

// normalised decodes JSON and drops what legitimately differs between apps (which app, errors, head, version, url;
// key order does not matter once decoded).
func normalised(body []byte) (any, error) {
	var v any
	if err := json.Unmarshal(body, &v); err != nil {
		return nil, fmt.Errorf("not JSON: %.120s", body)
	}
	if m, ok := v.(map[string]any); ok {
		if props, ok := m["props"].(map[string]any); ok {
			delete(props, "app")
			delete(props, "errors")
			delete(props, "head") // Laravel for Go always adds the <title> tags
			m = map[string]any{"component": m["component"], "props": props}
			return m, nil
		}
	}
	return v, nil
}

func firstDifference(a, b any, path string) string {
	switch av := a.(type) {
	case map[string]any:
		bv, ok := b.(map[string]any)
		if !ok {
			return path + ": different types"
		}
		keys := make([]string, 0, len(av))
		for k := range av {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if !reflect.DeepEqual(av[k], bv[k]) {
				return firstDifference(av[k], bv[k], path+"."+k)
			}
		}
		for k := range bv {
			if _, ok := av[k]; !ok {
				return path + "." + k + ": extra key"
			}
		}
	case []any:
		bv, ok := b.([]any)
		if !ok || len(av) != len(bv) {
			return fmt.Sprintf("%s: list of %d vs %v", path, len(av), lenOf(b))
		}
		for i := range av {
			if !reflect.DeepEqual(av[i], bv[i]) {
				return firstDifference(av[i], bv[i], fmt.Sprintf("%s[%d]", path, i))
			}
		}
	}
	return fmt.Sprintf("%s: %v vs %v", path, short(a), short(b))
}

func lenOf(v any) any {
	if l, ok := v.([]any); ok {
		return len(l)
	}
	return short(v)
}

func short(v any) string {
	s := fmt.Sprint(v)
	if len(s) > 60 {
		return s[:60] + "…"
	}
	return s
}

// sample is one finished request.
type sample struct {
	latency time.Duration
	ok      bool
	status  int
	bytes   int
	late    bool   // answered after the scenario's time was up
	slow    bool   // the slow part of a steady mix
	problem string // why it failed
}

// clientsAndRate answers how many requests may be open at once, and how many start per second (0 = no limit).
func clientsAndRate(cfg Config, sc Scenario) (int, int) {
	switch {
	case cfg.Rate > 0:
		return cfg.Concurrency, cfg.Rate
	case sc.Steady:
		return max(cfg.Concurrency, steadyClients), cfg.Steady
	case sc.ManyClient:
		return cfg.Concurrency * manyClients, 0
	}
	return cfg.Concurrency, 0
}

// one sends a request and times it from since.
func one(client *http.Client, app App, req Request, since, deadline time.Time) sample {
	status, body, err := send(context.Background(), client, app, req)
	now := time.Now()
	s := sample{latency: now.Sub(since), ok: err == nil && status == req.Expect, status: status, bytes: len(body), late: now.After(deadline), slow: req.Slow}
	if err != nil {
		s.problem = trimError(err)
	} else if !s.ok {
		s.problem = fmt.Sprintf("HTTP %d", status)
	}
	return s
}

// load runs one scenario against one app for d with n closed-loop clients and returns every sample.
// When the time is up no new request starts, but the ones in flight are waited for and counted: dropping them would
// hide the slowest requests.
func load(cfg Config, client *http.Client, app App, sc Scenario, d time.Duration, seed uint64) ([]sample, time.Duration) {
	clients, rate := clientsAndRate(cfg, sc)
	if rate > 0 {
		return loadAtRate(clients, rate, client, app, sc, d, seed)
	}
	results := make([][]sample, clients)
	var wg sync.WaitGroup
	deadline := time.Now().Add(d)
	for w := range clients {
		wg.Go(func() {
			r := rand.New(rand.NewPCG(seed, uint64(w)))
			local := make([]sample, 0, 4096)
			for time.Now().Before(deadline) {
				req := sc.Next(r)
				local = append(local, one(client, app, req, time.Now(), deadline))
			}
			results[w] = local
		})
	}
	wg.Wait()
	return slices.Concat(results...), d
}

// loadAtRate sends rate requests per second, whatever the answers do, like visitors who do not wait for each other.
// Latency counts from the moment a request was due, so a server that falls behind cannot hide it.
func loadAtRate(clients, rate int, client *http.Client, app App, sc Scenario, d time.Duration, seed uint64) ([]sample, time.Duration) {
	all := make([]sample, int(d.Seconds()*float64(rate)))
	var wg sync.WaitGroup
	var next atomic.Int64
	started := time.Now()
	deadline := started.Add(d)
	for range min(clients, len(all)) {
		wg.Go(func() {
			for {
				i := int(next.Add(1)) - 1
				if i >= len(all) {
					return
				}
				due := started.Add(time.Duration(float64(i) / float64(rate) * float64(time.Second)))
				time.Sleep(time.Until(due))
				all[i] = one(client, app, sc.Next(rand.New(rand.NewPCG(seed, uint64(i)))), due, deadline)
			}
		})
	}
	wg.Wait()
	return all, d
}

func trimError(err error) string {
	s := err.Error()
	if errors.Is(err, context.DeadlineExceeded) || strings.Contains(s, "Client.Timeout") {
		return "timeout"
	}
	if i := strings.LastIndex(s, ": "); i >= 0 {
		s = s[i+2:]
	}
	if len(s) > 60 {
		s = s[:60]
	}
	return s
}

// Part is the slow 5% of a steady mix.
type Part struct {
	Requests int     `json:"requests"`
	Errors   int     `json:"errors"`
	P50Ms    float64 `json:"p50_ms"`
	P95Ms    float64 `json:"p95_ms"`
	P99Ms    float64 `json:"p99_ms"`
}

// Stats summarise one scenario on one app. Those of a steady mix leave out its slow requests, which are in Slow.
type Stats struct {
	App         string         `json:"app"`
	Scenario    string         `json:"scenario"`
	Requests    int            `json:"requests"`
	Errors      int            `json:"errors"`
	ErrorRate   float64        `json:"error_rate"`
	RPS         float64        `json:"rps"`
	MeanMs      float64        `json:"mean_ms"`
	P50Ms       float64        `json:"p50_ms"`
	P90Ms       float64        `json:"p90_ms"`
	P95Ms       float64        `json:"p95_ms"`
	P99Ms       float64        `json:"p99_ms"`
	MaxMs       float64        `json:"max_ms"`
	AvgBytes    int            `json:"avg_bytes"`
	ErrorKinds  map[string]int `json:"error_kinds,omitempty"`
	DurationSec float64        `json:"duration_sec"`
	Run         int            `json:"run,omitempty"` // which run; not set in the combined numbers
	RPSMin      float64        `json:"rps_min"`       // of all runs
	RPSMax      float64        `json:"rps_max"`
	Usage       *Usage         `json:"usage,omitempty"`
	Slow        *Part          `json:"slow,omitempty"`
	LoadCPU     float64        `json:"load_cpu,omitempty"` // of the load test server itself, 0 to 1: near 1, it was the limit
}

// combine answers one Stats per app and scenario: the median of its runs, with the lowest and highest throughput.
// Requests and errors are added up.
func combine(runs []Stats) []Stats {
	var out []Stats
	for i, first := range runs {
		same := func(s Stats) bool { return s.App == first.App && s.Scenario == first.Scenario }
		if slices.IndexFunc(runs, same) != i {
			continue
		}
		var group []Stats
		for _, s := range runs {
			if same(s) {
				group = append(group, s)
			}
		}
		mid := func(value func(Stats) float64) float64 {
			v := make([]float64, len(group))
			for i, s := range group {
				v[i] = value(s)
			}
			return median(v)
		}
		c := Stats{App: first.App, Scenario: first.Scenario, DurationSec: first.DurationSec, AvgBytes: first.AvgBytes, ErrorKinds: map[string]int{},
			RPS: mid(func(s Stats) float64 { return s.RPS }), MeanMs: mid(func(s Stats) float64 { return s.MeanMs }),
			P50Ms: mid(func(s Stats) float64 { return s.P50Ms }), P90Ms: mid(func(s Stats) float64 { return s.P90Ms }),
			P95Ms: mid(func(s Stats) float64 { return s.P95Ms }), P99Ms: mid(func(s Stats) float64 { return s.P99Ms }),
			RPSMin: first.RPS, RPSMax: first.RPS}
		measured := true
		for _, s := range group {
			c.Requests += s.Requests
			c.Errors += s.Errors
			c.MaxMs = max(c.MaxMs, s.MaxMs)
			c.LoadCPU = max(c.LoadCPU, s.LoadCPU)
			c.RPSMin, c.RPSMax = min(c.RPSMin, s.RPS), max(c.RPSMax, s.RPS)
			for kind, n := range s.ErrorKinds {
				c.ErrorKinds[kind] += n
			}
			measured = measured && s.Usage != nil
		}
		if c.Requests > 0 {
			c.ErrorRate = float64(c.Errors) / float64(c.Requests)
		}
		if measured {
			c.Usage = &Usage{MemoryMB: mid(func(s Stats) float64 { return s.Usage.MemoryMB }), CPUCores: mid(func(s Stats) float64 { return s.Usage.CPUCores }),
				ServerCPU: mid(func(s Stats) float64 { return s.Usage.ServerCPU })}
			for _, s := range group {
				c.Usage.MemoryMaxMB = max(c.Usage.MemoryMaxMB, s.Usage.MemoryMaxMB)
			}
		}
		if first.Slow != nil {
			c.Slow = &Part{P50Ms: mid(func(s Stats) float64 { return s.Slow.P50Ms }), P95Ms: mid(func(s Stats) float64 { return s.Slow.P95Ms }),
				P99Ms: mid(func(s Stats) float64 { return s.Slow.P99Ms })}
			for _, s := range group {
				c.Slow.Requests += s.Slow.Requests
				c.Slow.Errors += s.Slow.Errors
			}
		}
		out = append(out, c)
	}
	return out
}

func median(v []float64) float64 {
	slices.Sort(v)
	if n := len(v); n%2 == 0 {
		return (v[n/2-1] + v[n/2]) / 2
	}
	return v[len(v)/2]
}

// summariseMix summarises a steady mix: the fast pages, and the slow requests apart from them.
func summariseMix(app, scenario string, samples []sample, elapsed time.Duration) Stats {
	var fast, slow []sample
	for _, x := range samples {
		if x.slow {
			slow = append(slow, x)
		} else {
			fast = append(fast, x)
		}
	}
	s, part := summarise(app, scenario, fast, elapsed), summarise(app, scenario, slow, elapsed)
	s.Slow = &Part{part.Requests, part.Errors, part.P50Ms, part.P95Ms, part.P99Ms}
	return s
}

func summarise(app, scenario string, samples []sample, elapsed time.Duration) Stats {
	s := Stats{App: app, Scenario: scenario, Requests: len(samples), ErrorKinds: map[string]int{}, DurationSec: elapsed.Seconds()}
	if len(samples) == 0 {
		return s
	}
	lat := make([]time.Duration, 0, len(samples))
	var sum time.Duration
	var bytes int
	ok, inTime := 0, 0
	for _, x := range samples {
		if x.ok {
			ok++
			if !x.late {
				inTime++
			}
			lat = append(lat, x.latency)
			sum += x.latency
			bytes += x.bytes
		} else {
			s.ErrorKinds[x.problem]++
		}
	}
	s.Errors = len(samples) - ok
	s.ErrorRate = float64(s.Errors) / float64(len(samples))
	s.RPS = float64(inTime) / elapsed.Seconds()
	if ok == 0 {
		return s
	}
	sort.Slice(lat, func(i, j int) bool { return lat[i] < lat[j] })
	ms := func(d time.Duration) float64 { return float64(d.Microseconds()) / 1000 }
	pct := func(p float64) float64 { return ms(lat[min(len(lat)-1, int(p*float64(len(lat))))]) }
	s.MeanMs = ms(sum / time.Duration(ok))
	s.P50Ms, s.P90Ms, s.P95Ms, s.P99Ms = pct(0.50), pct(0.90), pct(0.95), pct(0.99)
	s.MaxMs = ms(lat[len(lat)-1])
	s.AvgBytes = bytes / ok
	return s
}

// Result is everything one run produced (results.json).
type Result struct {
	StartedAt   time.Time          `json:"started_at"`
	FinishedAt  time.Time          `json:"finished_at"`
	GoOS        string             `json:"os"`
	Apps        []App              `json:"apps"`
	Concurrency int                `json:"concurrency"`
	DurationSec float64            `json:"duration_sec"`
	WarmupSec   float64            `json:"warmup_sec"`
	HTTP2       bool               `json:"http2"`
	Seed        uint64             `json:"seed"`
	Check       []string           `json:"check_problems"`
	Resets      []string           `json:"resets"`
	RunCount    int                `json:"runs"`
	Rate        int                `json:"rate,omitempty"`
	Steady      int                `json:"steady_rate"`
	Stats       []Stats            `json:"stats"` // the median of the runs
	EachRun     []Stats            `json:"each_run"`
	IdleMB      map[string]float64 `json:"idle_memory_mb,omitempty"`
}

// ready starts the application, when they run one at a time, and notes the memory it uses before any load.
func ready(cfg Config, client *http.Client, app App, first bool, res *Result) error {
	if err := prepare(cfg, client, app); err != nil {
		return err
	}
	if cfg.Agent == "" || !first {
		return nil
	}
	reading, err := fetchReading(cfg, client)
	if err != nil {
		return err
	}
	used, ok := reading.Apps[app.Name]
	if !ok {
		return fmt.Errorf("agent: %q is not running, or the agent does not watch it (--unit %s=…)", app.Name, app.Name)
	}
	res.IdleMB[app.Name] = float64(used.MemoryBytes) / (1 << 20)
	return nil
}

func run(cfg Config) error {
	client := newClient(cfg)
	res := Result{StartedAt: time.Now(), GoOS: runtime.GOOS + "/" + runtime.GOARCH, Apps: cfg.Apps,
		Concurrency: cfg.Concurrency, DurationSec: cfg.Duration.Seconds(), WarmupSec: cfg.Warmup.Seconds(), HTTP2: cfg.HTTP2, Seed: cfg.Seed, RunCount: cfg.Runs, Rate: cfg.Rate, Steady: cfg.Steady}
	total := time.Duration(cfg.Runs*len(cfg.Apps)) * (cfg.Warmup + time.Duration(len(cfg.Scenarios))*cfg.Duration)
	fmt.Printf("lbench: %d runs × %d apps × %d scenarios × %s at %d clients (about %s plus resets)\n",
		cfg.Runs, len(cfg.Apps), len(cfg.Scenarios), cfg.Duration, cfg.Concurrency, total.Round(time.Second))

	if cfg.Agent != "" {
		res.IdleMB = map[string]float64{}
	}
	if cfg.Solo {
		defer func() {
			if err := tellAgent(cfg, "/all"); err != nil {
				fmt.Println("lbench: could not start the other applications again:", err)
			}
		}()
	}
	if !cfg.SkipReset {
		fmt.Println("\n== correctness check (freshly reset data)")
		if err := reset(cfg, client); err != nil {
			return err
		}
	}
	problems, err := check(cfg, client)
	if err != nil {
		return err
	}
	res.Check = problems
	res.Apps = cfg.Apps
	// Saved after every scenario: a run takes hours, and what is measured stays measured.
	dir := ""
	save := func() error {
		res.Stats = combine(res.EachRun)
		res.FinishedAt = time.Now()
		dir, err = writeReport(cfg, res)
		return err
	}

	for n := 0; n < cfg.Runs; n++ {
		for i := range cfg.Apps {
			// Each run starts with the next app, so none always goes first.
			app := cfg.Apps[(i+n)%len(cfg.Apps)]
			fmt.Printf("\n== run %d of %d: %s\n", n+1, cfg.Runs, app.Name)
			if !cfg.SkipReset {
				t := time.Now()
				if err := reset(cfg, client); err != nil {
					return err
				}
				res.Resets = append(res.Resets, fmt.Sprintf("%s: %s", app.Name, time.Since(t).Round(time.Second)))
			}
			if err := ready(cfg, client, app, n == 0, &res); err != nil {
				fmt.Println("  skipped:", err)
				res.Check = append(res.Check, fmt.Sprintf("run %d: %v", n+1, err))
				if err := save(); err != nil {
					return err
				}
				continue
			}
			if cfg.Warmup > 0 {
				fmt.Printf("  warm-up %s…\n", cfg.Warmup)
				load(cfg, client, app, scenarioByName("mixed"), cfg.Warmup, cfg.Seed+1000)
			}
			for _, sc := range cfg.Scenarios {
				stop := watch(cfg, app.Name)
				// Every app gets the same requests; every run gets others.
				cfg.Payments.setDelay(sc.Wait)
				busy, all := ownCPU()
				samples, elapsed := load(cfg, client, app, sc, cfg.Duration, cfg.Seed+uint64(n))
				busyNow, allNow := ownCPU()
				usage := stop()
				cfg.Payments.setDelay(0)
				summary := summarise
				if sc.Steady {
					summary = summariseMix
				}
				st := summary(app.Name, sc.Name, samples, elapsed)
				st.Run, st.RPSMin, st.RPSMax, st.Usage = n+1, st.RPS, st.RPS, usage
				if allNow > all {
					st.LoadCPU = float64(busyNow-busy) / float64(allNow-all)
				}
				res.EachRun = append(res.EachRun, st)
				fmt.Printf("  %-20s %8.1f req/s   p50 %7.1f ms   p95 %7.1f ms   p99 %7.1f ms   max %7.0f ms   errors %d",
					sc.Name, st.RPS, st.P50Ms, st.P95Ms, st.P99Ms, st.MaxMs, st.Errors)
				if st.Slow != nil {
					fmt.Printf("   the other 5%%: p50 %.1f ms, p95 %.1f ms, errors %d", st.Slow.P50Ms, st.Slow.P95Ms, st.Slow.Errors)
				}
				if usage != nil {
					fmt.Printf("   %5.0f MB   %4.1f cores   server %3.0f%%", usage.MemoryMB, usage.CPUCores, usage.ServerCPU*100)
				}
				if st.LoadCPU > 0 {
					fmt.Printf("   lbench %3.0f%%", st.LoadCPU*100)
				}
				fmt.Println()
				if err := save(); err != nil {
					return err
				}
				client.CloseIdleConnections()
				time.Sleep(2 * time.Second) // let the server settle between scenarios
			}
		}
	}
	fmt.Printf("\nReport: %s/report.md, %s/report.html, raw numbers in %s/results.json\n", dir, dir, dir)
	return nil
}
