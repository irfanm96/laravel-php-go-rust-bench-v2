package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"
)

// Payments plays the other service that GET /api/payments/{id} waits for: every answer takes as long as the running
// scenario says. It runs inside lbench, on the load test server, so waiting for it costs the application server nothing.
type Payments struct {
	mu      sync.Mutex
	delay   time.Duration
	changed chan struct{} // closed when the delay changes
}

func startPayments(listen string) (*Payments, error) {
	p := &Payments{changed: make(chan struct{})}
	l, err := net.Listen("tcp", listen)
	if err != nil {
		return nil, fmt.Errorf("payment service: %w", err)
	}
	go http.Serve(l, p)
	return p, nil
}

// setDelay also ends the wait of every open request when the new delay is 0, so one scenario's queue does not run into
// the next one.
func (p *Payments) setDelay(d time.Duration) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.delay = d
	close(p.changed)
	p.changed = make(chan struct{})
}

func (p *Payments) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.URL.Path[min(len("/payments/"), len(r.URL.Path)):], 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	due := time.Now()
	p.mu.Lock()
	due = due.Add(p.delay)
	p.mu.Unlock()
	for {
		p.mu.Lock()
		delay, changed := p.delay, p.changed
		p.mu.Unlock()
		wait := time.Until(due)
		if delay == 0 || wait <= 0 {
			break
		}
		timer := time.NewTimer(wait)
		select {
		case <-timer.C:
		case <-changed:
		case <-r.Context().Done():
			timer.Stop()
			return
		}
		timer.Stop()
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{"id": id, "status": "paid", "amount_cents": 199 + id*37%99800})
}
