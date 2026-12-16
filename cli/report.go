package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func writeReport(cfg Config, res Result) (string, error) {
	dir := filepath.Join(cfg.Out, res.StartedAt.Format("2006-01-02_15-04-05"))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	raw, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "results.json"), raw, 0o644); err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "report.md"), []byte(markdown(cfg, res)), 0o644); err != nil {
		return "", err
	}
	f, err := os.Create(filepath.Join(dir, "report.html"))
	if err != nil {
		return "", err
	}
	defer f.Close()
	return dir, reportPage.Execute(f, view(cfg, res))
}

func statFor(res Result, app, scenario string) (Stats, bool) {
	for _, s := range res.Stats {
		if s.App == app && s.Scenario == scenario {
			return s, true
		}
	}
	return Stats{}, false
}

// groupsOf answers the report's parts, in the order of the scenarios.
func groupsOf(cfg Config) []string {
	var out []string
	for _, sc := range cfg.Scenarios {
		if !slices.Contains(out, sc.Group) {
			out = append(out, sc.Group)
		}
	}
	return out
}

// relative: the geometric mean, over a group's scenarios, of an app's throughput relative to the first app's.
func relative(cfg Config, res Result, group, app string) float64 {
	sum, n := 0.0, 0
	for _, sc := range cfg.Scenarios {
		a, _ := statFor(res, app, sc.Name)
		b, _ := statFor(res, cfg.Apps[0].Name, sc.Name)
		if sc.Group == group && a.RPS > 0 && b.RPS > 0 {
			sum += math.Log(a.RPS / b.RPS)
			n++
		}
	}
	if n == 0 {
		return 0
	}
	return math.Exp(sum / float64(n))
}

// flatOut: the scenario's result is how many requests per second the app managed.
func flatOut(res Result, sc Scenario) bool { return res.Rate == 0 && !sc.Steady }

// averaged: the group's scenarios are alike enough for one average.
func averaged(res Result, group string) bool {
	return res.Rate == 0 && group != groupSlow && group != groupSteady
}

// fastest answers the app that beat every other one in every run, or "" when the runs overlap (or there is only one).
func fastest(cfg Config, res Result, scenario string) string {
	if res.RunCount < 2 || !flatOut(res, scenarioByName(scenario)) {
		return ""
	}
	for _, app := range cfg.Apps {
		a, _ := statFor(res, app.Name, scenario)
		if !slices.ContainsFunc(cfg.Apps, func(other App) bool {
			b, _ := statFor(res, other.Name, scenario)
			return other.Name != app.Name && b.RPSMax >= a.RPSMin
		}) {
			return app.Name
		}
	}
	return ""
}

func setup(res Result) string {
	load := fmt.Sprintf("%d clients, each sending its next request when the last one is answered", res.Concurrency)
	if res.Rate > 0 {
		load = fmt.Sprintf("a fixed %d requests per second, at most %d at once", res.Rate, res.Concurrency)
	}
	return fmt.Sprintf("%s · %s · %s per scenario after %s of warm-up · %d run(s) · HTTP/%s",
		res.StartedAt.UTC().Format("2006-01-02 15:04 UTC"), load, time.Duration(res.DurationSec*float64(time.Second)),
		time.Duration(res.WarmupSec*float64(time.Second)), res.RunCount, map[bool]string{true: "2", false: "1.1"}[res.HTTP2])
}

func steadyNote(res Result) string {
	rate := res.Steady
	if res.Rate > 0 {
		rate = res.Rate
	}
	return fmt.Sprintf("%d requests per second, whatever the answers do; 5%% of them are slow.", rate)
}

const loadLimit = 0.85

// loadLimited lists the results where the load test server was nearly out of CPU: there, the application can do more.
func loadLimited(res Result) []string {
	var out []string
	for _, s := range res.Stats {
		if s.LoadCPU >= loadLimit {
			out = append(out, fmt.Sprintf("%s, %s (%.0f%% CPU)", s.Scenario, s.App, s.LoadCPU*100))
		}
	}
	return out
}

func number(v float64) string {
	if v >= 1000 {
		return fmt.Sprintf("%.0f", v)
	}
	return fmt.Sprintf("%.1f", v)
}

func markdown(cfg Config, res Result) string {
	var b strings.Builder
	any := func(Scenario) bool { return true }
	table := func(title, note string, include func(Scenario) bool, cell func(app App, sc Scenario, s Stats) string) {
		if !slices.ContainsFunc(cfg.Scenarios, include) {
			return
		}
		fmt.Fprintf(&b, "\n## %s\n\n%s\n\n| Scenario |", title, note)
		for _, app := range cfg.Apps {
			fmt.Fprintf(&b, " %s |", app.Name)
		}
		fmt.Fprintf(&b, "\n|---|%s\n", strings.Repeat("---:|", len(cfg.Apps)))
		for _, sc := range cfg.Scenarios {
			if !include(sc) {
				continue
			}
			fmt.Fprintf(&b, "| %s |", sc.Name)
			for _, app := range cfg.Apps {
				s, _ := statFor(res, app.Name, sc.Name)
				fmt.Fprintf(&b, " %s |", cell(app, sc, s))
			}
			fmt.Fprintln(&b)
		}
	}

	fmt.Fprintf(&b, "# laravel-php-go-rust-bench v2 results\n\n%s\n\n", setup(res))
	for _, app := range cfg.Apps {
		fmt.Fprintf(&b, "- **%s**: %s\n", app.Name, app.Framework)
	}
	if len(res.Check) == 0 {
		fmt.Fprintf(&b, "\nCorrectness check: every app returned the same data.\n")
	} else {
		fmt.Fprintf(&b, "\n**Correctness check: %d problems** (the results may not be comparable):\n\n", len(res.Check))
		for _, p := range res.Check {
			fmt.Fprintf(&b, "- %s\n", p)
		}
	}

	if limited := loadLimited(res); len(limited) > 0 {
		fmt.Fprintf(&b, "\n**The load test server was nearly out of CPU** in these, so the application may be faster than shown:\n\n- %s\n", strings.Join(limited, "\n- "))
	}

	if slices.ContainsFunc(groupsOf(cfg), func(g string) bool { return averaged(res, g) }) {
		fmt.Fprintf(&b, "\n## Throughput relative to %s\n\nGeometric mean over each group's scenarios.\n\n| Group |", cfg.Apps[0].Name)
		for _, app := range cfg.Apps {
			fmt.Fprintf(&b, " %s |", app.Name)
		}
		fmt.Fprintf(&b, "\n|---|%s\n", strings.Repeat("---:|", len(cfg.Apps)))
		for _, g := range groupsOf(cfg) {
			if !averaged(res, g) {
				continue
			}
			fmt.Fprintf(&b, "| %s |", g)
			for _, app := range cfg.Apps {
				fmt.Fprintf(&b, " %.2f× |", relative(cfg, res, g, app.Name))
			}
			fmt.Fprintln(&b)
		}
	}

	note := "The median of the runs (lowest–highest). **Bold**: faster than every other app in every run; no bold means too close to call."
	if res.RunCount < 2 {
		note = "One run: small differences mean nothing."
	}
	throughput := func(sc Scenario) bool { return !sc.Steady }
	table("Requests per second", note, throughput, func(app App, sc Scenario, s Stats) string {
		v := number(s.RPS)
		if fastest(cfg, res, sc.Name) == app.Name {
			v = "**" + v + "**"
		}
		if res.RunCount > 1 {
			v += fmt.Sprintf(" (%s–%s)", number(s.RPSMin), number(s.RPSMax))
		}
		return v
	})
	latency := func(_ App, _ Scenario, s Stats) string {
		return fmt.Sprintf("%.1f / %.1f / %.1f", s.P50Ms, s.P95Ms, s.P99Ms)
	}
	table("Latency", "Milliseconds, p50 / p95 / p99.", throughput, latency)
	steady := func(sc Scenario) bool { return sc.Steady }
	table(groupSteady, steadyNote(res)+" Latency of the **fast pages only**, in milliseconds, p50 / p95 / p99.", steady, latency)
	table("The slow requests themselves", "The other 5%, in milliseconds, p50 / p95 / p99. In `steady` they are a fast report.", steady, func(_ App, _ Scenario, s Stats) string {
		if s.Slow == nil {
			return "–"
		}
		return fmt.Sprintf("%.1f / %.1f / %.1f", s.Slow.P50Ms, s.Slow.P95Ms, s.Slow.P99Ms)
	})
	if res.IdleMB != nil {
		fmt.Fprintf(&b, "\n## Memory before any load\n\n")
		for _, app := range cfg.Apps {
			fmt.Fprintf(&b, "- **%s**: %.0f MB\n", app.Name, res.IdleMB[app.Name])
		}
		table("Memory and CPU", "Memory in MB, average (highest) / CPU cores the app used / CPU of the whole server.", any, func(_ App, _ Scenario, s Stats) string {
			if s.Usage == nil {
				return "–"
			}
			return fmt.Sprintf("%.0f (%.0f) / %.2f / %.0f%%", s.Usage.MemoryMB, s.Usage.MemoryMaxMB, s.Usage.CPUCores, s.Usage.ServerCPU*100)
		})
	}

	fmt.Fprintf(&b, "\n## Errors\n\n")
	failed := false
	for _, s := range res.Stats {
		if s.Errors > 0 {
			failed = true
			fmt.Fprintf(&b, "- %s / %s: %d of %d (%.2f%%) %v\n", s.App, s.Scenario, s.Errors, s.Requests, s.ErrorRate*100, s.ErrorKinds)
		}
		if s.Slow != nil && s.Slow.Errors > 0 {
			failed = true
			fmt.Fprintf(&b, "- %s / %s, the slow requests: %d of %d\n", s.App, s.Scenario, s.Slow.Errors, s.Slow.Requests)
		}
	}
	if !failed {
		fmt.Fprintf(&b, "None.\n")
	}
	fmt.Fprintf(&b, "\n## Scenarios\n\n")
	for _, sc := range cfg.Scenarios {
		fmt.Fprintf(&b, "- **%s** (%s): %s\n", sc.Name, strings.ToLower(sc.Group), sc.Description)
	}
	return b.String()
}

type bar struct {
	App   string
	Label string
	Width float64
	Color string
	Best  bool
}

type panel struct {
	Title, Note string
	Bars        []bar
}

type row struct {
	Scenario    string
	Description string
	Left, Right panel
	Stats       []Stats
}

type section struct {
	Name     string
	Relative []bar
	Note     string
	Rows     []row
}

// Each language keeps its usual colour.
var colors = map[string]string{"php": "#777bb3", "frankenphp": "#c026d3", "swoole": "#16a34a", "roadrunner": "#ca9a04", "symfony": "#475569", "go": "#00a5cf", "rust": "#d9622b"}

func colorOf(app string) string {
	if c, ok := colors[app]; ok {
		return c
	}
	return "#64748b"
}

func bars(cfg Config, value func(App) (float64, string, bool)) []bar {
	var out []bar
	highest := 0.0
	for _, app := range cfg.Apps {
		v, _, _ := value(app)
		highest = math.Max(highest, v)
	}
	for _, app := range cfg.Apps {
		v, label, best := value(app)
		width := 0.0
		if highest > 0 {
			width = math.Max(0.5, v/highest*100)
		}
		out = append(out, bar{app.Name, label, width, colorOf(app.Name), best})
	}
	return out
}

func view(cfg Config, res Result) map[string]any {
	var sections []section
	for _, g := range groupsOf(cfg) {
		s := section{Name: g}
		if g == groupSteady {
			s.Note = steadyNote(res)
		}
		if averaged(res, g) {
			s.Relative = bars(cfg, func(app App) (float64, string, bool) {
				v := relative(cfg, res, g, app.Name)
				return v, fmt.Sprintf("%.2f×", v), false
			})
		}
		for _, sc := range cfg.Scenarios {
			if sc.Group != g {
				continue
			}
			r := row{Scenario: sc.Name, Description: sc.Description}
			r.Left = panel{"Requests per second", "higher is better", bars(cfg, func(app App) (float64, string, bool) {
				st, _ := statFor(res, app.Name, sc.Name)
				return st.RPS, number(st.RPS) + " req/s", fastest(cfg, res, sc.Name) == app.Name
			})}
			p95 := bars(cfg, func(app App) (float64, string, bool) {
				st, _ := statFor(res, app.Name, sc.Name)
				return st.P95Ms, fmt.Sprintf("%.1f ms", st.P95Ms), false
			})
			r.Right = panel{"p95 latency", "lower is better", p95}
			if sc.Steady {
				r.Left = panel{"Fast pages, p95 latency", "lower is better", p95}
				r.Right = panel{"The other 5%, p95 latency", "lower is better", bars(cfg, func(app App) (float64, string, bool) {
					st, _ := statFor(res, app.Name, sc.Name)
					if st.Slow == nil {
						return 0, "–", false
					}
					return st.Slow.P95Ms, fmt.Sprintf("%.1f ms", st.Slow.P95Ms), false
				})}
			}
			for _, app := range cfg.Apps {
				st, _ := statFor(res, app.Name, sc.Name)
				r.Stats = append(r.Stats, st)
			}
			s.Rows = append(s.Rows, r)
		}
		sections = append(sections, s)
	}
	var idle []bar
	if res.IdleMB != nil {
		idle = bars(cfg, func(app App) (float64, string, bool) {
			return res.IdleMB[app.Name], fmt.Sprintf("%.0f MB", res.IdleMB[app.Name]), false
		})
	}
	return map[string]any{"Res": res, "Setup": setup(res), "Sections": sections, "Base": cfg.Apps[0].Name, "Idle": idle, "Limited": loadLimited(res)}
}

var reportPage = template.Must(template.New("report").Funcs(template.FuncMap{
	"f1":      func(v float64) string { return fmt.Sprintf("%.1f", v) },
	"f0":      func(v float64) string { return fmt.Sprintf("%.0f", v) },
	"f2":      func(v float64) string { return fmt.Sprintf("%.2f", v) },
	"percent": func(v float64) string { return fmt.Sprintf("%.0f%%", v*100) },
}).Parse(`<!DOCTYPE html>
<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"><title>laravel-php-go-rust-bench v2</title>
<style>
body{font-family:ui-sans-serif,system-ui,sans-serif;color:#111827;background:#f8fafc;margin:0}
main{max-width:72rem;margin:0 auto;padding:2rem 1rem}
h1{margin:0 0 .25rem}h2{margin:2.5rem 0 .5rem}h3{margin:0}.muted{color:#6b7280}
.card{background:#fff;border-radius:.75rem;padding:1.25rem;margin:1rem 0;box-shadow:0 1px 2px rgb(0 0 0/.06);overflow-x:auto}
.grid{display:grid;grid-template-columns:repeat(auto-fit,minmax(20rem,1fr));gap:1.5rem}.bar{display:flex;align-items:center;gap:.5rem;margin:.3rem 0;font-size:.85rem}
.bar .name{width:5.5rem}.bar .track{flex:1;background:#f1f5f9;border-radius:.25rem}.bar .fill{height:1.1rem;border-radius:.25rem}
.bar .val{width:7rem;text-align:right;font-variant-numeric:tabular-nums}.best{font-weight:700}
table{width:100%;border-collapse:collapse;font-size:.8rem;margin-top:.75rem;font-variant-numeric:tabular-nums}th,td{padding:.3rem .5rem;border-bottom:1px solid #e5e7eb;text-align:right}
th:first-child,td:first-child{text-align:left}.warn{background:#fef3c7;border-radius:.5rem;padding:.75rem}
</style></head><body><main>
{{define "bars"}}{{range .}}<div class="bar"><span class="name">{{.App}}</span><span class="track"><div class="fill" style="width:{{.Width}}%;background:{{.Color}}"></div></span><span class="val{{if .Best}} best{{end}}">{{.Label}}</span></div>{{end}}{{end}}
<h1>laravel-php-go-rust-bench v2</h1>
<p class="muted">{{.Setup}}</p>
<ul>{{range .Res.Apps}}<li><strong>{{.Name}}</strong>: {{.Framework}}</li>{{end}}</ul>
{{if .Res.Check}}<div class="warn"><strong>Correctness check: {{len .Res.Check}} problems</strong> (the results may not be comparable)<ul>{{range .Res.Check}}<li>{{.}}</li>{{end}}</ul></div>
{{else}}<p>Correctness check: every app returned the same data.</p>{{end}}
{{if .Limited}}<div class="warn"><strong>The load test server was nearly out of CPU</strong> in these, so the application may be faster than shown<ul>{{range .Limited}}<li>{{.}}</li>{{end}}</ul></div>{{end}}
<p class="muted">{{if gt .Res.RunCount 1}}Numbers are the median of {{.Res.RunCount}} runs. Bold: faster than every other app in every run; no bold means too close to call.{{else}}One run: small differences mean nothing.{{end}}</p>
{{if .Idle}}<h2>Memory before any load</h2><div class="card">{{template "bars" .Idle}}</div>{{end}}
{{range .Sections}}<h2>{{.Name}}</h2>
{{if .Note}}<p class="muted">{{.Note}} The table counts the fast pages only.</p>{{end}}
{{if .Relative}}<div class="card"><h3>Throughput relative to {{$.Base}}</h3>{{template "bars" .Relative}}</div>{{end}}
{{range .Rows}}<div class="card"><h3>{{.Scenario}}</h3><p class="muted">{{.Description}}</p>
<div class="grid"><div><strong>{{.Left.Title}}</strong> <span class="muted">{{.Left.Note}}</span>{{template "bars" .Left.Bars}}</div>
<div><strong>{{.Right.Title}}</strong> <span class="muted">{{.Right.Note}}</span>{{template "bars" .Right.Bars}}</div></div>
<table><tr><th>app</th><th>requests</th><th>errors</th><th>req/s</th><th>lowest–highest</th><th>p50</th><th>p95</th><th>p99</th><th>max</th>{{if $.Idle}}<th>memory</th><th>app CPU cores</th><th>server CPU</th>{{end}}</tr>
{{range .Stats}}<tr><td>{{.App}}</td><td>{{.Requests}}</td><td>{{.Errors}}</td><td>{{f1 .RPS}}</td><td>{{f1 .RPSMin}}–{{f1 .RPSMax}}</td><td>{{f1 .P50Ms}}</td><td>{{f1 .P95Ms}}</td><td>{{f1 .P99Ms}}</td><td>{{f1 .MaxMs}}</td>{{if $.Idle}}{{if .Usage}}<td>{{f0 .Usage.MemoryMB}} MB</td><td>{{f2 .Usage.CPUCores}}</td><td>{{percent .Usage.ServerCPU}}</td>{{else}}<td>–</td><td>–</td><td>–</td>{{end}}{{end}}</tr>{{end}}
</table></div>{{end}}{{end}}
<p class="muted">Times in milliseconds, measured by the client.</p>
</main></body></html>`))
