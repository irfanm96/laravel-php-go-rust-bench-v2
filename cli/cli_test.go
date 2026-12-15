package main

import (
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAgentReportsUsage(t *testing.T) {
	dir := t.TempDir()
	stat := filepath.Join(dir, "stat")
	write(t, stat, "cpu  100 0 50 800 50 0 0 0 0 0\ncpu0 1 2 3\n")
	write(t, filepath.Join(dir, "memory.stat"), "anon 104857600\nfile 999999999\nshmem 20971520\n")
	write(t, filepath.Join(dir, "cpu.stat"), "usage_usec 1000000\nuser_usec 1\n")
	server := httptest.NewServer(agentHandler(stat, map[string]string{"php": dir}, "secret"))
	defer server.Close()

	if _, err := fetchReading(Config{Agent: server.URL, Token: "wrong"}, server.Client()); err == nil {
		t.Fatal("a wrong token was accepted")
	}
	cfg := Config{Agent: server.URL, Token: "secret"}
	r, err := fetchReading(cfg, server.Client())
	if err != nil || r.Apps["php"].MemoryBytes != 120<<20 || r.Busy != 150 || r.All != 1000 {
		t.Fatalf("reading %+v, %v", r, err)
	}

	stop := watch(cfg, "php")
	time.Sleep(200 * time.Millisecond)
	write(t, stat, "cpu  160 0 70 820 50 0 0 0 0 0\n")
	write(t, filepath.Join(dir, "cpu.stat"), "usage_usec 1400000\n")
	u := stop()
	if u == nil || u.MemoryMB != 120 || u.ServerCPU != 0.8 || u.CPUCores < 1 || u.CPUCores > 2.1 {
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
