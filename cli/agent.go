package main

import (
	"bufio"
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// The agent runs on the application server and answers what each application uses right now, from its systemd unit's
// cgroup, so every worker process of an application counts and shared memory counts once.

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

type unitFlag map[string]string

func (u unitFlag) String() string { return fmt.Sprint(map[string]string(u)) }

func (u unitFlag) Set(v string) error {
	name, unit, ok := strings.Cut(v, "=")
	if !ok || name == "" || unit == "" {
		return errors.New("use name=unit (for example go=bench-go.service)")
	}
	u[name] = unit
	return nil
}

func agent(args []string) error {
	fs := flag.NewFlagSet("agent", flag.ExitOnError)
	units := unitFlag{}
	fs.Var(units, "unit", "an application and its systemd unit, name=unit (repeat)")
	listen := fs.String("listen", "127.0.0.1:9300", "address to answer on: the server's private address")
	token := fs.String("token", os.Getenv("BENCH_TOKEN"), "the token the load tester sends")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if len(units) == 0 || *token == "" {
		return errors.New("agent: give --token and at least one --unit name=unit")
	}
	groups := map[string]string{}
	for name, unit := range units {
		dir, err := cgroupOf(unit)
		if err != nil {
			return err
		}
		groups[name] = dir
		fmt.Printf("%s: %s\n", name, dir)
	}
	if _, err := read("/proc/stat", groups); err != nil {
		return err
	}
	fmt.Printf("agent: answering on http://%s\n", *listen)
	return http.ListenAndServe(*listen, agentHandler("/proc/stat", groups, *token))
}

func agentHandler(stat string, groups map[string]string, token string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Bench-Token")), []byte(token)) != 1 {
			http.NotFound(w, r)
			return
		}
		reading, err := read(stat, groups)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(reading)
	})
}

func cgroupOf(unit string) (string, error) {
	if strings.HasPrefix(unit, "/") {
		return unit, nil
	}
	out, err := exec.Command("systemctl", "show", "--property=ControlGroup", "--value", unit).Output()
	group := strings.TrimSpace(string(out))
	if err != nil || group == "" {
		return "", fmt.Errorf("agent: %s has no control group: is it running?", unit)
	}
	return filepath.Join("/sys/fs/cgroup", group), nil
}

func read(stat string, groups map[string]string) (Reading, error) {
	out := Reading{Apps: map[string]AppReading{}}
	raw, err := os.ReadFile(stat)
	if err != nil {
		return out, err
	}
	line, _, _ := strings.Cut(string(raw), "\n")
	// cpu user nice system idle iowait irq softirq steal (guest time is already part of user)
	fields := strings.Fields(line)
	for i := 1; i < len(fields) && i <= 8; i++ {
		n, _ := strconv.ParseUint(fields[i], 10, 64)
		out.All += n
		if i != 4 && i != 5 {
			out.Busy += n
		}
	}
	for name, dir := range groups {
		memory, err := keys(filepath.Join(dir, "memory.stat"))
		if err != nil {
			return out, err
		}
		cpu, err := keys(filepath.Join(dir, "cpu.stat"))
		if err != nil {
			return out, err
		}
		out.Apps[name] = AppReading{MemoryBytes: memory["anon"] + memory["shmem"], CPUMicros: cpu["usage_usec"]}
	}
	return out, nil
}

// keys reads a "name value" file.
func keys(path string) (map[string]uint64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]uint64{}
	for s := bufio.NewScanner(f); s.Scan(); {
		if name, value, ok := strings.Cut(s.Text(), " "); ok {
			out[name], _ = strconv.ParseUint(value, 10, 64)
		}
	}
	return out, nil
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
