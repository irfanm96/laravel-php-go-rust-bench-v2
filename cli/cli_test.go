package main

import (
	"context"
	"crypto/x509"
	"fmt"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestUsageComparesReadingsOfTheAgent(t *testing.T) {
	var reads atomic.Uint64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := reads.Add(1) // 80% of the server is busy, and the application uses 100 MB
		fmt.Fprintf(w, `{"apps":{"go":{"memory_bytes":%d,"cpu_usec":%d}},"cpu_busy":%d,"cpu_total":%d}`, 100<<20, n*1000, n*80, n*100)
	}))
	defer server.Close()
	stop := watch(Config{Agent: server.URL}, "go")
	time.Sleep(50 * time.Millisecond)
	if u := stop(); u == nil || u.MemoryMB != 100 || math.Abs(u.ServerCPU-0.8) > 0.001 || u.CPUCores <= 0 {
		t.Fatalf("usage %+v", u)
	}
}

func TestCombineTakesTheMedianAndTheSpread(t *testing.T) {
	runs := []Stats{{App: "go", Scenario: "up", RPS: 30, Requests: 3}, {App: "php", Scenario: "up", RPS: 5}, {App: "go", Scenario: "up", RPS: 10, Requests: 1, Errors: 1}, {App: "go", Scenario: "up", RPS: 20, Requests: 2}}
	c := combine(runs)
	if len(c) != 2 || c[0].RPS != 20 || c[0].RPSMin != 10 || c[0].RPSMax != 30 || c[0].Requests != 6 || c[0].Errors != 1 {
		t.Fatalf("%+v", c)
	}
}

// A server that stalls once must show the wait of every request that was due meanwhile.
func TestFixedRateCountsFromWhenARequestWasDue(t *testing.T) {
	first := true
	lock := make(chan struct{}, 1)
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		lock <- struct{}{}
		defer func() { <-lock }()
		if first {
			first = false
			time.Sleep(300 * time.Millisecond)
		}
	}))
	defer server.Close()
	sc := Scenario{Next: func(*rand.Rand) Request { return Request{Method: "GET", Path: "/", Expect: 200} }}
	samples, d := load(Config{Rate: 100, Concurrency: 1}, server.Client(), App{URL: server.URL}, sc, time.Second, 1)
	st := summarise("x", "x", samples, d)
	if st.Requests != 100 || st.Errors != 0 || st.P90Ms < 150 || st.P50Ms > 50 {
		t.Fatalf("%+v", st)
	}
}

// Fast pages must not inherit the latency of the slow requests next to them.
func TestSteadyMixCountsSlowRequestsApart(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/slow" {
			time.Sleep(100 * time.Millisecond)
		}
	}))
	defer server.Close()
	sc := Scenario{Steady: true, Next: func(r *rand.Rand) Request {
		if r.IntN(10) == 0 {
			return Request{Method: "GET", Path: "/slow", Expect: 200, Slow: true}
		}
		return Request{Method: "GET", Path: "/", Expect: 200}
	}}
	samples, d := load(Config{Steady: 200, Concurrency: 1}, server.Client(), App{URL: server.URL}, sc, time.Second, 1)
	st := summariseMix("x", "x", samples, d)
	if st.Requests+st.Slow.Requests != 200 || st.Slow.Requests == 0 || st.Slow.P50Ms < 100 || st.P95Ms > 50 {
		t.Fatalf("%+v %+v", st, st.Slow)
	}
}

func TestPaymentServiceWaitsAndLetsGo(t *testing.T) {
	p := &Payments{changed: make(chan struct{})}
	server := httptest.NewServer(p)
	defer server.Close()
	ask := func() time.Duration {
		started := time.Now()
		resp, err := http.Get(server.URL + "/payments/7")
		if err != nil || resp.StatusCode != 200 {
			t.Fatalf("%v %v", resp, err)
		}
		resp.Body.Close()
		return time.Since(started)
	}
	p.setDelay(100 * time.Millisecond)
	if took := ask(); took < 100*time.Millisecond || took > time.Second {
		t.Fatalf("took %s", took)
	}
	p.setDelay(time.Minute)
	time.AfterFunc(50*time.Millisecond, func() { p.setDelay(0) })
	if took := ask(); took > 5*time.Second {
		t.Fatalf("an open request kept waiting: %s", took)
	}
}

func TestOneAtATimeStartsTheAppAndWaitsForIt(t *testing.T) {
	running, asked := "", 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/only" && r.Method == http.MethodPost && r.Header.Get("X-Bench-Token") == "secret":
			running = r.URL.Query().Get("app")
		case r.URL.Path == "/up" && running == "go":
			if asked++; asked < 2 {
				w.WriteHeader(http.StatusBadGateway) // still starting
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer server.Close()
	cfg := Config{Solo: true, Agent: server.URL, Token: "secret", StartWait: 3 * time.Second, Timeout: time.Second}
	if err := prepare(cfg, newClient(cfg), App{Name: "go", URL: server.URL}); err != nil || asked != 2 {
		t.Fatalf("go: %v after %d tries", err, asked)
	}
	cfg.StartWait = time.Second
	if err := prepare(cfg, newClient(cfg), App{Name: "rust", URL: server.URL}); err == nil {
		t.Fatal("an application that never answers counts as started")
	}
}

func TestConnectSkipsDNSAndTrustsTheGivenAuthority(t *testing.T) {
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, r.Host) }))
	defer server.Close()
	_, port, _ := net.SplitHostPort(server.Listener.Addr().String())
	roots := x509.NewCertPool()
	cfg := Config{Connect: "127.0.0.1", Roots: roots, Timeout: time.Second}
	app := App{Name: "go", URL: "https://example.com:" + port} // the test certificate is for example.com
	if _, _, err := send(context.Background(), newClient(cfg), app, get("/")); err == nil {
		t.Fatal("trusted a certificate of an unknown authority")
	}
	roots.AddCert(server.Certificate())
	if _, body, err := send(context.Background(), newClient(cfg), app, get("/")); err != nil || string(body) != "example.com:"+port {
		t.Fatalf("got %q, %v", body, err)
	}
}

func TestReportWarnsWhenTheLoadTestServerWasTheLimit(t *testing.T) {
	cfg := Config{Out: t.TempDir(), Apps: []App{{Name: "go"}, {Name: "rust"}}, Scenarios: []Scenario{scenarioByName("up")}}
	// rust is not measured yet: the report is written after every scenario.
	res := Result{Apps: cfg.Apps, Stats: []Stats{{App: "go", Scenario: "up", RPS: 9, LoadCPU: 0.97}}}
	dir, err := writeReport(cfg, res)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"report.md", "report.html"} {
		text, _ := os.ReadFile(filepath.Join(dir, name))
		if !strings.Contains(string(text), "up, go (97% CPU)") {
			t.Errorf("%s does not warn", name)
		}
	}
}
