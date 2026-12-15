package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The agent (deploy/agent.py) runs on the application server. It answers what each application uses right now, and can
// run them one at a time.

// Reading is one answer of the agent. The CPU values are counters: the difference of two readings is the usage.
type Reading struct {
	Apps map[string]AppReading `json:"apps"`
	Busy uint64                `json:"cpu_busy"`  // of the whole machine, in clock ticks over all CPUs
	All  uint64                `json:"cpu_total"` // busy + idle
}

type AppReading struct {
	MemoryBytes uint64 `json:"memory_bytes"` // anonymous + shared memory, without the file cache
	CPUMicros   uint64 `json:"cpu_usec"`
}

// prepare leaves only this application running, when they run one at a time, and waits until it answers.
func prepare(cfg Config, client *http.Client, app App) error {
	if !cfg.Solo {
		return nil
	}
	client.CloseIdleConnections()
	if err := tellAgent(cfg, "/only?app="+url.QueryEscape(app.Name)); err != nil {
		return err
	}
	status, err := 0, error(nil)
	for deadline := time.Now().Add(cfg.StartWait); time.Now().Before(deadline); time.Sleep(500 * time.Millisecond) {
		if status, _, err = send(context.Background(), client, app, get("/up")); err == nil && status == 200 {
			return nil
		}
	}
	return fmt.Errorf("%s did not start: GET /up answered %d %v", app.Name, status, err)
}

func tellAgent(cfg Config, action string) error {
	req, err := http.NewRequest(http.MethodPost, strings.TrimRight(cfg.Agent, "/")+action, nil)
	if err != nil {
		return err
	}
	req.Header.Set("X-Bench-Token", cfg.Token)
	resp, err := (&http.Client{Timeout: 3 * time.Minute}).Do(req)
	if err != nil {
		return fmt.Errorf("agent: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		var answer struct {
			Message string `json:"message"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&answer)
		return fmt.Errorf("agent: %s answered %d: %s", action, resp.StatusCode, answer.Message)
	}
	return nil
}

// ownCPU answers the busy and total CPU time of the machine lbench runs on; zeros where that is not known (macOS).
func ownCPU() (busy, all uint64) {
	raw, err := os.ReadFile("/proc/stat")
	if err != nil {
		return 0, 0
	}
	line, _, _ := strings.Cut(string(raw), "\n")
	for i, field := range strings.Fields(line) {
		if i == 0 || i > 8 {
			continue
		}
		n, _ := strconv.ParseUint(field, 10, 64)
		all += n
		if i != 4 && i != 5 { // idle, iowait
			busy += n
		}
	}
	return busy, all
}

// Usage is what an application used during one scenario.
type Usage struct {
	MemoryMB    float64 `json:"memory_mb"`     // average
	MemoryMaxMB float64 `json:"memory_max_mb"` // highest reading
	CPUCores    float64 `json:"cpu_cores"`     // of this application
	ServerCPU   float64 `json:"server_cpu"`    // of the whole server, 0 to 1
}

func fetchReading(cfg Config, client *http.Client) (Reading, error) {
	var out Reading
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.Agent, nil)
	if err != nil {
		return out, err
	}
	req.Header.Set("X-Bench-Token", cfg.Token)
	resp, err := client.Do(req)
	if err != nil {
		return out, fmt.Errorf("agent: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return out, fmt.Errorf("agent: answered %d (is the token right?)", resp.StatusCode)
	}
	return out, json.NewDecoder(resp.Body).Decode(&out)
}

// watch reads the agent every half second until stop is called, which answers the usage in between.
func watch(cfg Config, app string) (stop func() *Usage) {
	if cfg.Agent == "" {
		return func() *Usage { return nil }
	}
	client := &http.Client{} // its own connection, so it never waits behind the load
	type point struct {
		at time.Time
		Reading
	}
	var points []point
	take := func() {
		if r, err := fetchReading(cfg, client); err == nil {
			points = append(points, point{time.Now(), r})
		}
	}
	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		tick := time.NewTicker(500 * time.Millisecond)
		defer tick.Stop()
		take()
		for {
			select {
			case <-done:
				take()
				return
			case <-tick.C:
				take()
			}
		}
	}()
	return func() *Usage {
		close(done)
		wg.Wait()
		client.CloseIdleConnections()
		if len(points) < 2 {
			return nil
		}
		first, last := points[0], points[len(points)-1]
		u := &Usage{}
		for _, p := range points {
			mb := float64(p.Apps[app].MemoryBytes) / (1 << 20)
			u.MemoryMB += mb / float64(len(points))
			u.MemoryMaxMB = max(u.MemoryMaxMB, mb)
		}
		u.CPUCores = float64(last.Apps[app].CPUMicros-first.Apps[app].CPUMicros) / float64(last.at.Sub(first.at).Microseconds())
		if last.All > first.All {
			u.ServerCPU = float64(last.Busy-first.Busy) / float64(last.All-first.All)
		}
		return u
	}
}
