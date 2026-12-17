#!/usr/bin/env python3
"""Builds the results pages in this folder from the results-*.json files: python3 docs/build.py"""
import html
import json
import math
import os

HERE = os.path.dirname(os.path.abspath(__file__))
APPS = [("php", "Laravel · PHP-FPM"), ("frankenphp", "Laravel · FrankenPHP"), ("swoole", "Laravel · Swoole"),
        ("roadrunner", "Laravel · RoadRunner"), ("symfony", "Symfony · PHP-FPM"), ("go", "Laravel for Go"), ("rust", "Laravel for Rust")]
SERVERS = [
    {"id": "t3-small", "name": "t3.small", "cpu": "2 vCPU (Intel)", "ram": "2 GB", "workers": 10},
    {"id": "m8g-medium", "name": "m8g.medium", "cpu": "1 vCPU (Graviton4)", "ram": "4 GB", "workers": 20},
    {"id": "t3-large", "name": "t3.large", "cpu": "2 vCPU (Intel)", "ram": "8 GB", "workers": 40},
    {"id": "t3-xlarge", "name": "t3.xlarge", "cpu": "4 vCPU (Intel)", "ram": "16 GB", "workers": 80},
]
# Averages and ranges leave out the t3.large: it was slower than the smaller t3.small, and we don't know why.
COMPARED = [s for s in SERVERS if s["id"] != "t3-large"]
GROUPS = [("No database", ["up", "catalog"]),
          ("Pages", ["dashboard", "products", "search", "order", "order_html", "sales"]),
          ("API reads", ["customer"]), ("API writes", ["create_order"]), ("Mixed traffic", ["mixed"])]
SCENARIOS = {
    "up": "Plain text: the framework and network floor", "catalog": "500 products filtered and sorted in memory",
    "dashboard": "Stored totals and the latest 10 orders", "products": "25 products after any point in the list",
    "search": "Product name prefix search", "order": "One order with customer and items",
    "order_html": "The same as a first visit: full HTML", "sales": "Revenue per day, from a daily rollup",
    "customer": "JSON: order count and lifetime value", "create_order": "JSON: an order with 1–5 items, in a transaction",
    "mixed": "A weighted mix of the above", "sales_live": "Slow in the database: up to 120,000 orders",
    "orders_report": "Slow in the application: 20,000 orders in code", "payment": "Slow elsewhere: waits 200 ms"}
STEADY = {"steady": "Nothing slow", "steady_sales_live": "5% slow database report", "steady_orders_report": "5% slow report in code",
          "steady_payment": "5% wait 200 ms", "steady_outage": "5% wait 5 seconds"}

for server in SERVERS:
    with open(os.path.join(HERE, f"results-{server['id']}.json")) as f:
        server["data"] = json.load(f)
    server["stats"] = {(s["app"], s["scenario"]): s for s in server["data"]["stats"]}


def relative(server, app, scenarios):
    s = server["stats"]
    return math.exp(sum(math.log(s[app, x]["rps"] / s["php", x]["rps"]) for x in scenarios) / len(scenarios))


def num(v):
    return f"{v:,.0f}" if v >= 100 else f"{v:.1f}"


def ms(v):
    return f"{v / 1000:.1f} s" if v >= 1000 else f"{v:.0f} ms" if v >= 10 else f"{v:.1f} ms"


def times(v):
    return f"{v:.1f}×"


SHORT = {"php": "PHP-FPM", "frankenphp": "FrankenPHP", "swoole": "Swoole", "roadrunner": "RoadRunner", "symfony": "Symfony", "go": "Go", "rust": "Rust"}
PHP = ("php", "frankenphp", "swoole", "roadrunner", "symfony")


def average(values):
    return math.exp(sum(math.log(v) for v in values) / len(values))


def winners(values, low=False):
    """Everyone within 10% of the best result: with one run per server, less than that is a tie."""
    if not values:
        return []
    order = sorted(values, key=values.get, reverse=not low)
    best = values[order[0]]
    return [a for a in order if (values[a] <= best * 1.1 if low else values[a] * 1.1 >= best)]


def chips(apps):
    return "".join(f'<span class="chip"><i class="s-{a}"></i>{SHORT[a]}</span>' for a in apps)


def pill(apps):
    if not apps or len(apps) > 3:
        return '<span class="win none">No clear difference</span>'
    return f'<span class="win">Best: {chips(apps)}</span>'


def bars(rows, low=False):
    """rows: (app label, app, value, shown value, tooltip); drawn best first, the winners marked"""
    best = winners({r[1]: r[2] for r in rows}, low)
    best = best if len(best) <= 3 else []
    top = max(r[2] for r in rows) or 1
    return "".join(
        f'<div class="b{" w" if app in best else ""}" tabindex="0" data-tip="{html.escape(tip)}"><span class="l">{label}</span>'
        f'<span class="t"><i class="s-{app}" style="width:{100 * value / top:.2f}%"></i></span><span class="v">{shown}</span></div>'
        for label, app, value, shown, tip in sorted(rows, key=lambda r: r[2] if low else -r[2]))


def table(head, rows, caption=""):
    cells = "".join(f'<th scope="col"{"" if i == 0 else " class=num"}>{h}</th>' for i, h in enumerate(head))
    body = "".join("<tr>" + "".join(f'<th scope="row">{c}</th>' if i == 0 else f'<td class="num">{c}</td>' for i, c in enumerate(r)) + "</tr>" for r in rows)
    return f'<div class="scroll"><table>{f"<caption>{caption}</caption>" if caption else ""}<thead><tr>{cells}</tr></thead><tbody>{body}</tbody></table></div>'


KEY = '<p class="key"><b>p50</b> half of the requests were faster · <b>p95</b> 95% were faster · <b>p99</b> 99% were faster. Shorter is better. Sorted by p50, the median; each chart has its own scale. p99 varies a lot between runs, so read it as a rough size.</p>'


def short(v):
    return f"{v / 1000:.0f}s" if v >= 10000 else f"{v / 1000:.1f}s" if v >= 1000 else f"{v:.0f}" if v >= 10 else f"{v:.1f}"


def median_winners(get, scenario):
    """The lowest median, among the applications that answered at least 99% of the requests. One run is not enough to rank p99."""
    if scenario == "steady_sales_live":  # the overloaded database decides this one
        return []
    return winners({a: get[a, scenario]["p50_ms"] for a, _ in APPS if get[a, scenario]["error_rate"] < .01}, True)


def percentiles(get, scenario):
    """One row per application, with a bar for p50, p95 and p99 on the same scale."""
    stats = sorted([(app, label, get[app, scenario]) for app, label in APPS], key=lambda r: r[2]["p50_ms"])
    best = median_winners(get, scenario)
    best = best if len(best) <= 3 else []
    top = max(x["p99_ms"] for _, _, x in stats)
    rows = ""
    for app, label, x in stats:
        tip = f"{label}\np50 {ms(x['p50_ms'])}\np90 {ms(x['p90_ms'])}\np95 {ms(x['p95_ms'])}\np99 {ms(x['p99_ms'])}\nSlowest {ms(x['max_ms'])}"
        if x["errors"]:
            tip += f"\n{100 * x['error_rate']:.1f}% failed"
        cells = "".join(f'<span class="m"><span class="t"><i class="s-{app}" style="width:{100 * x[k] / top:.2f}%"></i></span><span class="n">{short(x[k])}</span></span>' for k in ("p50_ms", "p95_ms", "p99_ms"))
        rows += f'<div class="p{" w" if app in best else ""}" tabindex="0" data-tip="{html.escape(tip)}"><span class="l">{label}</span>{cells}</div>'
    return f'<div class="p h"><span></span><span>p50</span><span>p95</span><span>p99</span></div>{rows}'


def cpu_ms(x):
    return 1000 * x["usage"]["cpu_cores"] / x["rps"]


CSS = """
:root{color-scheme:light;--band:#f4f5f7;--line:#e3e5e9;--track:#eef0f3;--text:#0e0f12;--soft:#5a5f69;--php:#ff2d20;--frankenphp:#91aa29;--swoole:#008ddf;--roadrunner:#777bb4;--symfony:#000;--go:#00add8;--rust:#dea584}
*{box-sizing:border-box;min-width:0}html{scroll-behavior:smooth;scroll-padding-top:76px}body{margin:0;background:#fff;color:var(--text);font:15.5px/1.55 ui-sans-serif,-apple-system,"Segoe UI",Roboto,sans-serif;overflow-x:clip}a{color:inherit}
.top{position:sticky;top:0;z-index:5;background:#fff;border-bottom:1px solid var(--line)}.top div,.in{max-width:1200px;margin:0 auto;padding-inline:max(20px,env(safe-area-inset-left))}
.top div{display:flex;gap:4px;overflow-x:auto;padding-block:10px}.top a{flex:none;padding:7px 14px;border-radius:6px;font-size:14.5px;text-decoration:none;color:var(--soft)}.top a:hover{background:var(--band);color:var(--text)}.top a[aria-current]{background:var(--band);color:var(--text);font-weight:600}
header{padding-top:40px}h1{font-size:clamp(25px,2.8vw,32px);line-height:1.2;letter-spacing:-.015em;font-weight:650;margin:0 0 10px}h2{font-size:21px;line-height:1.3;letter-spacing:-.01em;font-weight:650;margin:0 0 6px}
dl{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:0 40px;margin:24px 0 0;border-top:1px solid var(--line);font-size:14.5px}dl div{display:grid;grid-template-columns:150px minmax(0,1fr);gap:14px;padding:10px 0;border-bottom:1px solid var(--line)}dt{color:var(--soft)}dd{margin:0}.gap{margin:30px 0 4px}h3{font-size:16px;font-weight:650;margin:0}h4{font-size:14px;font-weight:600;color:var(--soft);margin:0 0 6px}
.lede{color:var(--soft);margin:0;max-width:75ch}.sub{margin:0 0 22px;color:var(--soft);max-width:72ch}section{margin-top:52px}
.two{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:14px}.card{background:#fff;border:1px solid var(--line);border-radius:8px;padding:18px 20px}.card+.card{margin-top:14px}.two>.card+.card{margin-top:0}.head{display:flex;flex-wrap:wrap;justify-content:space-between;align-items:center;gap:8px}.d{font-size:14px;color:var(--soft);margin:3px 0 14px}
.win{display:inline-flex;flex-wrap:wrap;align-items:center;gap:4px 9px;font-size:13.5px;color:var(--soft)}.win .chip{font-weight:600;color:var(--text)}
.chip{font-weight:700}.win.none{background:var(--track);color:var(--soft)}.win i{box-shadow:0 0 0 1.5px #fff}
.chip{display:inline-flex;align-items:center;gap:6px;white-space:nowrap}.chip i{width:10px;height:10px;border-radius:99px;flex:none}.score table{table-layout:fixed}.score td,.score tbody th{vertical-align:top}.score .chip{font-weight:600;margin-right:10px}.one{display:block;white-space:nowrap}.score small{display:block;font-size:13px;color:var(--soft);margin-top:3px}
.b{display:grid;grid-template-columns:158px 1fr 62px;gap:10px;align-items:center;font-size:14px;padding:4px 8px;margin:0 -8px;border-radius:8px;outline-offset:2px}.t{display:block}.t i{display:block;height:14px;min-width:2px;border-radius:0 4px 4px 0}.b:hover,.p:not(.h):hover{background:var(--track)}.w{background:var(--band);font-weight:600}
.v,.n{text-align:right;font-variant-numeric:tabular-nums}@@COLOURS@@
.p{display:grid;grid-template-columns:150px repeat(3,minmax(0,1fr));gap:12px;align-items:center;font-size:14px;padding:4px 8px;margin:0 -8px;border-radius:8px;outline-offset:2px}.h{color:var(--soft);font-size:13px;font-weight:600}.m{display:grid;grid-template-columns:1fr 40px;gap:5px;align-items:center}.key{font-size:15px;color:var(--soft);margin:0 0 16px}.key b{color:var(--text)}
.pair{display:grid;grid-template-columns:minmax(0,4fr) minmax(0,6fr);gap:38px}.say{font-size:15px;margin:16px 0 0;color:var(--soft);max-width:80ch}.notes{margin:0;padding-left:20px;max-width:82ch}.notes li{margin:10px 0}
details{border-top:1px solid var(--line)}details:first-of-type{border-top:0}summary{cursor:pointer;padding:12px 0;font-weight:500}.scroll{overflow-x:auto}table{width:100%;border-collapse:collapse;font-size:15px;font-variant-numeric:tabular-nums}caption{text-align:left;font-weight:600;padding-bottom:8px}th,td{padding:11px 10px;border-bottom:1px solid var(--line);text-align:left}tbody tr:last-child>*{border-bottom:0}thead th{font-size:13.5px;color:var(--soft);font-weight:500}tbody th{font-weight:600}.num{text-align:right;white-space:nowrap}thead .num{white-space:normal}details table{font-size:14px}
footer{background:var(--band);margin-top:88px;padding-block:34px;font-size:15px;color:var(--soft)}#tip{position:fixed;pointer-events:none;background:var(--text);color:#fff;border-radius:10px;padding:9px 13px;font-size:13px;white-space:pre-line;opacity:0;max-width:280px;z-index:9}:focus-visible{outline:2px solid var(--swoole)}
@media (max-width:900px){.pair,dl{grid-template-columns:minmax(0,1fr)}}
@media (max-width:760px){.two{grid-template-columns:minmax(0,1fr)}.card{padding:18px 16px}.p{grid-template-columns:94px repeat(3,minmax(0,1fr));gap:6px;font-size:13px}.m{grid-template-columns:1fr 32px;gap:3px}.b{grid-template-columns:140px 1fr 56px}dl div{grid-template-columns:104px minmax(0,1fr)}.score table{min-width:680px}}
@media (prefers-reduced-motion:reduce){html{scroll-behavior:auto}}
"""
CSS = CSS.replace("@@COLOURS@@", "".join(f".s-{a}{{background:var(--{a})}}" for a, _ in APPS))
JS = """const t=document.getElementById('tip');const at=(x,y)=>{t.style.left=Math.max(8,Math.min(x+14,innerWidth-t.offsetWidth-8))+'px';t.style.top=Math.max(8,Math.min(y+14,innerHeight-t.offsetHeight-8))+'px'};
document.querySelectorAll('[data-tip]').forEach(e=>{const on=(x,y)=>{t.textContent=e.dataset.tip;t.style.opacity=1;at(x,y)};e.onmousemove=m=>on(m.clientX,m.clientY);e.onfocus=()=>{const r=e.getBoundingClientRect();on(r.left+150,r.top)};e.onmouseleave=e.onblur=()=>t.style.opacity=0})"""


def page(file, title, description, body):
    nav = [("index.html", "All servers")] + [(f"results-{s['id']}.html", s["name"]) for s in SERVERS]
    links = "".join(f'<a href="{h}"{" aria-current=page" if h == file else ""}>{n}</a>' for h, n in nav)
    with open(os.path.join(HERE, file), "w") as f:
        f.write(f'<!doctype html>\n<html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">\n'
                f'<title>{title}</title><meta name="description" content="{description}"><style>{CSS}</style></head>\n<body><nav class="top"><div>{links}</div></nav>{body}</main>\n'
                f'<footer><div class="in">Code, data and raw numbers: <a href="https://github.com/irfanm96/laravel-php-go-rust-bench-v2">github.com/irfanm96/laravel-php-go-rust-bench-v2</a>. '
                f'The <a href="https://irfanm96.github.io/laravel-php-go-rust-bench/results.html">first version</a> measured over the internet, with the database on the same server.</div></footer>\n<div id="tip" role="status"></div><script>{JS}</script></body></html>\n')


def header(title, lede, facts):
    rows = "".join(f"<div><dt>{k}</dt><dd>{v}</dd></div>" for k, v in facts)
    return f'<main class="in"><header><h1>{title}</h1><p class="lede">{lede}</p><dl>{rows}</dl></header>'


def ranking(values):
    return '<div class="card">' + bars([(label, a, values[a], times(values[a]), f"{label}\n{values[a]:.2f}× Laravel on PHP-FPM") for a, label in APPS]) + "</div>"


# what the scoreboards compare: (label, value for a server and application, lower is better)
BOARD = [(f"{g}, requests per second", (lambda x: lambda s, a: relative(s, a, x))(x), False) for g, x in GROUPS[1:]] + [
    ("Median response time at full load", lambda s, a: s["stats"][a, "order"]["p50_ms"], True),
    ("Median response time at 200 requests per second", lambda s, a: s["stats"][a, "steady"]["p50_ms"], True),
    ("CPU time per page", lambda s, a: cpu_ms(s["stats"][a, "order"]), True),
    ("Memory", lambda s, a: s["stats"][a, "order"]["usage"]["memory_mb"], True)]


def scoreboard(servers):
    def cell(value, low, s):
        return chips(winners({a: value(s, a) for a, _ in APPS}, low)), chips(winners({a: value(s, a) for a in PHP}, low))
    if len(servers) == 1:
        head, rows = ["", "Best result", "Best PHP application"], [[label, *cell(v, low, servers[0])] for label, v, low in BOARD]
    else:
        head = [""] + [s["name"] for s in servers]
        rows = [[label] + ["{}<small>PHP: {}</small>".format(*cell(v, low, s)) for s in servers] for label, v, low in BOARD]
    return '<div class="card score">' + table(head, rows).replace(' class="num"', "").replace(" class=num", "") + "</div>"


V1 = "https://irfanm96.github.io/laravel-php-go-rust-bench/"
# version 1, as on its results pages: page, overall result for Go and Rust (PHP is 1.0), order pages per second for PHP, Go and Rust
V1_RESULTS = {"t3-small": ("results.html", (1.06, 1.04), (97.4, 99.4, 97.4)), "m8g-medium": ("results-m8g-medium.html", (1.06, 1.07), (100.0, 105.5, 95.1)),
              "t3-large": ("results-t3-large.html", (1.06, 1.08), (96.1, 97.3, 92.0)), "t3-xlarge": ("results-t3-xlarge.html", (1.08, 1.10), (78.3, 101.2, 98.6))}
V1_SCENARIOS = ["up", "dashboard", "products", "search", "order", "order_html", "sales", "customer", "create_order", "mixed"]
CHANGES = [
    ("Where the load came from", "A laptop about 300 ms away, over the internet", "A separate server in the same AWS zone, over private addresses"),
    ("Database", "MySQL on the application server, sharing its CPU", "MySQL on its own server (Amazon RDS)"),
    ("Queries", "Counted, skipped or grouped up to a million rows on every request", "Stored totals, keyset pagination, a daily rollup and covering indexes"),
    ("SQL in each application", "Slightly different", "The same statements, word for word"),
    ("PHP-FPM", "5 workers, the default", "10, 20, 40 or 80 fixed workers, depending on the server"),
    ("Applications", "Laravel on PHP-FPM, Go and Rust", "Also Octane on FrankenPHP, Swoole and RoadRunner, and Symfony"),
    ("Clients", "32", "64 (512 for the scenario that waits for another service)"),
    ("Scenarios", "10", "19: also work without a database, slow requests, and a fixed 200 requests per second"),
    ("Measured", "Requests per second and response times", "Also CPU and memory of each application"),
    ("Slowest requests", "Requests still running when a test ended were dropped", "They are waited for and counted")]


def version_one():
    changes = '<div class="card score">' + table(["", "Version 1", "Version 2"], CHANGES).replace(' class="num"', "").replace(" class=num", "") + "</div>"
    rows = []
    for s in SERVERS:
        file, overall, orders = V1_RESULTS[s["id"]]
        rows.append([f'<a href="{V1}{file}">{s["name"]}</a>'] + [f"{v:.2f}×" for v in overall] + [times(relative(s, a, V1_SCENARIOS)) for a in ("go", "rust")]
                    + [" / ".join(num(v) for v in orders), " / ".join(num(s["stats"][a, "order"]["rps"]) for a in ("php", "go", "rust"))])
    effect = '<div class="card">' + table(["Server (links to version 1)", "Go, v1", "Rust, v1", "Go, v2", "Rust, v2", "Order pages/s, v1<br>PHP / Go / Rust", "Order pages/s, v2<br>PHP / Go / Rust"], rows) + "</div>"
    return f"""<section id="version-1"><h2>Changes since version 1</h2><p class="sub"><a href="{V1}results.html">Version 1</a> (<a href="https://github.com/irfanm96/laravel-php-go-rust-bench">code</a>) compared Laravel on PHP-FPM, Go and Rust on the same four server types. It found Go and Rust only 4–10% ahead of PHP. Feedback on it pointed out that it mostly measured the network, unoptimized queries and a PHP-FPM with 5 workers. This version changes that.</p>{changes}
<h3 class="gap">Effect on the results</h3><p class="sub">Overall speed compared with Laravel on PHP-FPM (1.0×), over the ten scenarios that both versions have. The version 1 numbers are the ones on its results pages.</p>{effect}
<p class="say">In version 1, 32 clients that each waited about 300 ms could send about 100 requests per second at most, so every fast page stopped there in every language. Version 2 removes that limit and shows what the applications can do. The two results don't contradict each other: for users far away, most of the waiting time is the network, not the language. Don't compare the requests per second of the two versions as a speed improvement: the load, the queries and the database server all changed.</p></section>"""


def span(values):
    low, high = (f"{v:.0f}" if v >= 10 else f"{v:.1f}" for v in (min(values), max(values)))
    return f"{low}×" if low == high else f"{low}–{high}×"


def overview():
    ranges = table(["", "Pages", "API reads", "API writes", "Mixed traffic"],
                   [[label] + [span([relative(s, app, dict(GROUPS)[g]) for s in COMPARED]) for g in ("Pages", "API reads", "API writes", "Mixed traffic")]
                    for app, label in APPS if app != "php"])

    def grid(draw, who):
        return '<div class="two">' + "".join(f'<div class="card"><div class="head"><h3>{s["name"]}</h3>{pill(who(s))}</div><p class="d">{s["cpu"]}, {s["ram"]}, {s["workers"]} PHP workers</p>{draw(s)}</div>' for s in SERVERS) + "</div>"

    def cards(value, shown, tip, low=False):
        return grid(lambda s: bars([(label, app, value(s, app), shown(value(s, app)), tip(s, app, label)) for app, label in APPS], low),
                    lambda s: winners({app: value(s, app) for app, _ in APPS}, low))

    def order(s, a):
        return s["stats"][a, "order"]

    def spread(scenario):
        return grid(lambda s: percentiles(s["stats"], scenario), lambda s: median_winners(s["stats"], scenario))

    pages = cards(lambda s, a: relative(s, a, dict(GROUPS)["Pages"]), times,
                  lambda s, a, l: f"{l}, {s['name']}\nAn order page: {num(order(s, a)['rps'])} requests/s, median {ms(order(s, a)['p50_ms'])}")
    absolute = cards(lambda s, a: order(s, a)["rps"], num, lambda s, a, l: f"{l}, {s['name']}\n{num(order(s, a)['rps'])} requests/s\nServer CPU {100 * order(s, a)['usage']['server_cpu']:.0f}%")
    cpu = cards(lambda s, a: cpu_ms(order(s, a)), lambda v: f"{v:.2f} ms" if v < 1 else f"{v:.1f} ms",
                lambda s, a, l: f"{l}, {s['name']}\n{cpu_ms(order(s, a)):.2f} ms of CPU per order page\nOne CPU could serve {1000 / cpu_ms(order(s, a)):,.0f} per second, without nginx", True)
    memory = cards(lambda s, a: order(s, a)["usage"]["memory_mb"], lambda v: f"{v:,.0f} MB",
                   lambda s, a, l: f"{l}, {s['name']}\nBefore any load: {s['data']['idle_memory_mb'][a]:,.0f} MB\nServing order pages: {order(s, a)['usage']['memory_mb']:,.0f} MB", True)

    overall = {g: {a: average([relative(s, a, x) for s in COMPARED]) for a, _ in APPS} for g, x in GROUPS}
    speed = overall["Pages"]
    used = {a: average([order(s, a)["usage"]["memory_mb"] for s in COMPARED]) for a, _ in APPS}
    median = {x: {a: average([s["stats"][a, x]["p50_ms"] for s in COMPARED]) for a, _ in APPS} for x in ("order", "steady")}
    cpu_used = {a: average([cpu_ms(order(s, a)) for s in COMPARED]) for a, _ in APPS}

    def line(label, values, shown, low=False):
        def best(apps):
            first = winners({a: values[a] for a in apps}, low)
            return " ".join(f'<span class="one">{chips([a])} {shown(values[a])}</span>' for a in first)
        return [label, best(dict(APPS)), best(PHP), best(PHP[:4]), shown(values["php"])]
    summary = '<div class="card score sum">' + table(
        ["Average over three servers", "Best result", "Best PHP application", "Best way to run Laravel on PHP", "Laravel on PHP-FPM"],
        [line(f"{g}, requests per second", overall[g], times) for g in ("Pages", "API reads", "API writes", "Mixed traffic")] + [
            line("Median response time at full load", median["order"], ms, True), line("Median response time at 200 requests per second", median["steady"], ms, True),
            line("CPU time per page", cpu_used, lambda v: f"{v:.2f} ms", True), line("Memory", used, lambda v: f"{v:,.0f} MB", True)]).replace(' class="num"', "").replace(" class=num", "") + "</div>"

    def failed(scenario):
        return table([""] + [f"{s['name']}<br>{s['workers']} PHP workers" for s in SERVERS],
                     [[label] + [f"{100 * s['stats'][app, scenario]['error_rate']:.1f}%" if s["stats"][app, scenario]["errors"] else "0" for s in SERVERS] for app, label in APPS], "Fast pages that failed")
    page("index.html", "Laravel, Octane, Symfony, Go and Rust: benchmark results", "The same shop app on Laravel with PHP-FPM and Octane, Symfony, Laravel for Go and Laravel for Rust, load tested on four AWS servers.", f"""
{header("Laravel, Octane, Symfony, Go and Rust: benchmark results", "The same shop application was built on seven stacks and load tested on four AWS servers. All of them have the same pages, the same SQL and the same data.", [
    ("Applications", "Laravel on PHP-FPM; Laravel Octane on FrankenPHP, Swoole and RoadRunner; Symfony on PHP-FPM; Laravel for Go; Laravel for Rust"),
    ("Servers", "t3.small, m8g.medium, t3.large, t3.xlarge"),
    ("Database", "MySQL 8.4 on Amazon RDS (db.m7g.large), 1 million orders"),
    ("Load", "64 clients on a separate machine, 30 seconds per scenario"),
    ("Runs", "One per server, December 2026"),
    ("Version", '2 (<a href="#version-1">changes since version 1</a>)')])}
<section><h2>Summary of results</h2><p class="sub">Averages over the t3.small, m8g.medium and t3.xlarge; the t3.large is left out, for the reason under Limitations. Speed is relative to Laravel on PHP-FPM (1.0×). Results within 10% of the best are listed together, because a gap that small is not meaningful with one run per server.</p>{summary}</section>
<section><h2>Findings</h2><p class="sub">The ranges leave out the t3.large.</p><ul class="notes">
<li><b>Go and Rust handled the most requests.</b> When the application server was the limit, they served 9–15 times as many pages per second as Laravel on PHP-FPM. For placing orders it was 3–5 times. Rust was 19–29% ahead of Go on the t3.small and t3.xlarge; on the m8g.medium the gap was under 10%.</li>
<li><b>Symfony was the fastest PHP application,</b> with 2.3–2.8 times as many pages as Laravel on PHP-FPM, without Octane.</li>
<li><b>Octane increased Laravel's throughput by a smaller amount.</b> FrankenPHP and Swoole served 1.3–1.8 times as many pages, RoadRunner 1.0–1.2 times. All three used more memory than PHP-FPM, RoadRunner the most.</li>
<li><b>With plenty of spare capacity the differences were small.</b> At 200 requests per second on the t3.xlarge, the typical request took 2–7 ms in every application.</li>
<li><b>A slow database query limited all applications equally.</b> The heaviest sales report reached about 8 requests per second in each of them.</li>
<li><b>Go and Rust were not better at everything.</b> While that report ran next to fast pages, 99% of the fast pages came back within 3–11 seconds with Laravel on PHP-FPM, 9–28 seconds with Go and 7–20 seconds with Rust.</li>
</ul></section>
{version_one()}
<section><h2>Pages per second, average over three servers</h2><p class="sub">Geometric mean over six pages that read from the database, and over the t3.small, m8g.medium and t3.xlarge. Laravel on PHP-FPM is 1.0×.</p>{ranking(speed)}</section>
<section><h2>Best result per server</h2><p class="sub">The best result in each category, and below it the best PHP application. Results within 10% of the best are listed together.</p>{scoreboard(SERVERS)}</section>
<section><h2>Pages per second, compared with Laravel on PHP-FPM</h2><p class="sub">Geometric mean over six pages that read from the database. Laravel on PHP-FPM is 1.0×. Longer is faster.</p>{pages}</section>
<section><h2>All kinds of requests</h2><p class="sub">The lowest and highest result over the t3.small, m8g.medium and t3.xlarge, compared with Laravel on PHP-FPM. Reads gain most: one small query each. Writes gain least, probably because the database has to save each order to disk.</p><div class="card">{ranges}</div></section>
<section><h2>Order pages per second</h2><p class="sub">The actual numbers for one of the six pages: an order with its customer and items. Each chart has its own scale.</p>{absolute}</section>
<section><h2>Response times at full load: p50, p95 and p99</h2><p class="sub">The same order page while 64 clients send requests nonstop, so every server is as busy as it can be. An average hides the slow requests; p95 and p99 show them. In ms.</p>{KEY}{spread("order")}
<p class="say">At full load the response time mostly follows from the throughput: 64 clients share what the server can do. That is why Go and Rust are far ahead here. The next section uses a moderate, fixed load.</p></section>
<section><h2>Response times at 200 requests per second: p50, p95 and p99</h2><p class="sub">Every application gets the same load: 200 requests per second of mixed traffic, however fast it answers. In ms.</p>{KEY}{spread("steady")}
<p class="say">The typical request (p50) takes 2–14 ms in all seven. The same rate is not the same load, though: 200 requests per second is 29% of what Laravel on PHP-FPM can do on the t3.xlarge, 56% on the m8g.medium, 68% on the t3.small and 85% on the t3.large. A busy server shows in the slowest requests first. One run can't pin those down: when Laravel on PHP-FPM was repeated on the t3.large, its p50 stayed at 14 ms and its p99 went from 62 to 536 ms.</p></section>
<section><h2>CPU time per page</h2><p class="sub">How long one CPU works on one order page, in the application itself (without nginx and the database). Less is better: this is what decides how many pages a server can serve.</p>{cpu}</section>
<section><h2>Memory</h2><p class="sub">While serving order pages. Octane keeps the application in memory in every worker, so its memory grows with the number of workers.</p>{memory}</section>
<section><h2>When an external service is slow</h2><p class="sub">200 requests per second, and 5% of them wait 5 seconds for another service, such as a payment provider. The charts show the other 95%, which don't use that service, as far as they succeeded. In ms; s is seconds.</p>{KEY}{spread("steady_outage")}
<div class="card" style="margin-top:14px">{failed("steady_outage")}</div>
<p class="say">Ten requests per second that wait 5 seconds keep 50 PHP workers busy. With 10, 20 or 40 workers, fast pages had to queue. A request only counts as failed after 30 seconds without an answer: that was 35–77% of the fast pages with 10 workers and 4–25% with 20. With 40 almost none failed, but the typical fast page took 5–9 seconds, and the queue was still growing when the test ended. With 80 workers they were not affected. Go and Rust don't hold a worker while they wait, so they stayed fast on every server. More workers solve this for PHP, and cost memory.</p></section>
<section><h2>When the database is slow</h2><p class="sub">The same, but 5% of the requests are the heavy live sales report, which reads up to 120,000 orders. In ms; s is seconds.</p>{KEY}{spread("steady_sales_live")}
<div class="card" style="margin-top:14px">{failed("steady_sales_live")}</div>
<p class="say">No application did well here: the database itself is overloaded, so fast pages wait for it too, for seconds on most servers. The longest waits (p95) were with Go, Rust and Swoole, longer than with Laravel on PHP-FPM on every server. A faster application does not help when the database is the limit.</p></section>
<section><h2>How it was measured</h2><div class="card"><ul class="notes" style="margin-top:0">
<li><b>Three machines in one AWS zone:</b> the application server, the database (Amazon RDS, MySQL 8.4, db.m7g.large) and the load test server (c7i.xlarge). They talk over private addresses, so internet delay is left out, and neither MySQL nor the load test uses the application server's CPU.</li>
<li><b>The database is kept apart, not left out.</b> Every query still travels to it and back. Where it is the limit, the applications look more alike.</li>
<li><b>Load:</b> 64 clients over HTTPS, 15 seconds of warm-up, then 30 seconds per scenario. One application at a time; the others were stopped.</li>
<li><b>Same data:</b> 1 million orders and 4 million order items, put back before each application. All applications returned the same answers.</li>
<li><b>PHP 8.5</b> with a fixed number of workers, the same for all five PHP applications on a server, and OPcache in production mode. <code>php artisan optimize</code> ran for every Laravel application on PHP.</li>
<li><b>Database connections:</b> Go and Rust could open as many as there were PHP workers on that server. The PHP applications kept theirs open between requests.</li>
<li><b>Not the scripts in the repository:</b> the servers were set up with a deployment tool, with 10–80 workers and HTTPS. The scripts in <code>deploy/</code> set up 50 workers and plain HTTP.</li>
<li><b>Colours</b> are the ones each project is known by: Laravel red, FrankenPHP's green, Swoole's blue, Symfony black, Go cyan, and GitHub's colour for Rust. RoadRunner's logo is black too, so it has PHP's purple here.</li></ul></div></section>
<section><h2>Limitations</h2><ul class="notes">
<li><b>The averages are geometric means,</b> so each server counts equally.</li>
<li><b>One run per server.</b> The big gaps are similar on all servers; differences of about 10% mean nothing. That holds for requests per second and p50. p99 rests on the slowest 1% of the requests and varies far more, so nothing here is ranked by it.</li>
<li><b>Don't compare the t3.large with the other servers.</b> It was slower than the smaller t3.small, and we don't know why. The averages and ranges on this page leave it out; its own results are shown per server. Compare the applications there only with each other. Rust was measured there in a separate run a few hours later; Laravel on PHP-FPM, repeated in that run, was within about 5% in the main speed tests.</li>
<li><b>The t3 servers are burstable,</b> and share their physical machine with others.</li>
<li><b>FrankenPHP's writes on the m8g.medium (0.9×) come from a default.</b> FrankenPHP is built on Go, which uses one thread per CPU to run code, so here only one. With <code>GOMAXPROCS=4</code> it handled 44–66% more writes in a separate check. The charts show the default.</li>
<li><b>The database limits the fastest results.</b> On the t3.xlarge, Go and Rust both stopped at about 2,900 searches per second with more than half of the server idle. Writes are limited in the same way.</li>
<li><b>Plain SQL everywhere, no ORM.</b> With Eloquent or Doctrine ORM, PHP does more work per request than shown here.</li>
<li><b>Laravel for Go and Laravel for Rust are new</b> (version 0.3). The results are about them, not about every Go or Rust framework.</li></ul></section>""")


def single(s):
    get, separate = s["stats"], s["data"].get("separate_run")
    names = dict(APPS)
    groups = table([""] + [label for _, label in APPS], [[g] + [f"{relative(s, a, x):.2f}×" for a, _ in APPS] for g, x in GROUPS])

    def summary(x):
        rps = {a: get[a, x]["rps"] for a, _ in APPS}
        best, php = max(rps, key=rps.get), max(("php", "frankenphp", "swoole", "roadrunner", "symfony"), key=rps.get)
        if x == "sales_live":
            return "The database does all the work, so every application reaches the same number. It answered only about 300 requests per application, so p99 rests on a handful of them."
        text = f"Most requests: {names[best]}, {rps[best] / rps['php']:.1f}× Laravel on PHP-FPM. Best PHP application: {names[php]}, {rps[php] / rps['php']:.1f}×."
        if x == "payment":
            return text + f" This is 512 clients that mostly wait, so PHP's {s['workers']} workers set the limit: each can answer 5 per second."
        idle = [f"{label} ({100 * get[a, x]['usage']['server_cpu']:.0f}%)" for a, label in APPS if get[a, x]["usage"]["server_cpu"] < .85]
        return text + (f" The server still had CPU to spare with {', '.join(idle)}, so something else was the limit there." if idle else " The server's CPU was (almost) fully used with every application.")

    charts = "".join(f'<div class="card"><div class="head"><h3>{x}</h3>{pill(winners({a: get[a, x]["rps"] for a, _ in APPS}))}</div><p class="d">{d}</p><div class="pair"><div><h4>Requests per second</h4>' + bars([
        (label, a, get[a, x]["rps"], num(get[a, x]["rps"]), f"{label}\n{num(get[a, x]['rps'])} requests/s\nServer CPU {100 * get[a, x]['usage']['server_cpu']:.0f}%\nMemory {get[a, x]['usage']['memory_mb']:,.0f} MB")
        for a, label in APPS]) + f'</div><div><h4>Response time in ms (s: seconds)</h4>{percentiles(get, x)}</div></div><p class="say">{summary(x)}</p></div>' for x, d in SCENARIOS.items())

    def steady_card(x, d):
        bad = [f"{label} {100 * get[a, x]['error_rate']:.1f}%" for a, label in APPS if get[a, x]["errors"]]
        return f'<div class="card"><div class="head"><h3>{d}</h3>{pill(median_winners(get, x))}</div><p class="d">{x}</p>{percentiles(get, x)}<p class="say">{"Fast pages that failed: " + ", ".join(bad) + "." if bad else "No fast page failed."}</p></div>'
    steady = "".join(steady_card(x, d) for x, d in STEADY.items())

    def resource(title, text, value, shown):
        return f'<div class="card"><div class="head"><h3>{title}</h3>{pill(winners({a: value(a) for a, _ in APPS}, True))}</div><p class="d">{text}</p>' + bars([(label, a, value(a), shown(value(a)), f"{label}\n{shown(value(a))}") for a, label in APPS], True) + "</div>"
    mb = lambda v: f"{v:,.0f} MB"
    resources = (resource("CPU time per order page", "In the application itself, without nginx", lambda a: cpu_ms(get[a, "order"]), lambda v: f"{v:.2f} ms")
                 + resource("CPU time per order placed", "create_order", lambda a: cpu_ms(get[a, "create_order"]), lambda v: f"{v:.2f} ms")
                 + resource("Memory before any load", "Just started", lambda a: s["data"]["idle_memory_mb"][a], mb)
                 + resource("Memory at its highest", "In any scenario", lambda a: max(get[a, x]["usage"]["memory_max_mb"] for x in list(SCENARIOS) + list(STEADY)), mb))
    numbers = "".join(f"<details><summary>{x}</summary>" + table(
        ["", "Requests/s", "p50", "p90", "p95", "p99", "Slowest", "Failed", "Server CPU", "Memory"],
        [[label, num(v["rps"]), ms(v["p50_ms"]), ms(v["p90_ms"]), ms(v["p95_ms"]), ms(v["p99_ms"]), ms(v["max_ms"]), f"{v['errors']:,} of {v['requests']:,}" if v["errors"] else "0",
          f"{100 * v['usage']['server_cpu']:.0f}%", mb(v["usage"]["memory_mb"])] for a, label in APPS for v in [get[a, x]]]) + "</details>" for x in list(SCENARIOS) + list(STEADY))
    failed = [f"{label}, {x}: {get[a, x]['errors']:,} of {get[a, x]['requests']:,}" for a, label in APPS for x in list(SCENARIOS) + list(STEADY) if get[a, x]["errors"]]
    failed += [f"{label}, {x}, the slow requests: {slow['errors']} of {slow['requests']:,}" for a, label in APPS for x in STEADY
               if (slow := get[a, x].get("slow") or {}).get("errors")]
    notes = ""
    if separate:
        notes = ('<p class="sub"><b>Two things to know about this server.</b> It was slower than the smaller t3.small, and we don\'t know why, so don\'t compare it with the other servers. '
                 'And Rust was measured in a separate run a few hours later, in which Laravel on PHP-FPM was within about 5% of the numbers here in the main speed tests.</p>')
    speed = {a: relative(s, a, dict(GROUPS)["Pages"]) for a, _ in APPS}
    title = f"Benchmark results: {s['name']}"
    page(f"results-{s['id']}.html", f"Benchmark results on a {s['name']}", f"Laravel, Octane, Symfony, Go and Rust on an AWS {s['name']}: {s['cpu']}, {s['ram']}.", f"""
{header(title, "Detailed results for this server: throughput, response times, CPU and memory for every application and scenario.", [
    ("Server", f"AWS {s['name']}: {s['cpu']}, {s['ram']}"), ("PHP workers", f"{s['workers']} per application"),
    ("Load", "64 clients, 30 seconds per scenario"), ("Run", f"One, on {s['data']['started_at'][:10]}"),
    ("Database and load test", "On their own machines in the same AWS zone")])}
<section><h2>Pages per second</h2><p class="sub">Geometric mean over six pages that read from the database. Laravel on PHP-FPM is 1.0×.</p>{notes}{ranking(speed)}</section>
<section><h2>Best result per category</h2><p class="sub">Results within 10% of the best are listed together, because a gap that small is not meaningful with one run.</p>{scoreboard([s])}</section>
<section><h2>All kinds of requests, compared with Laravel on PHP-FPM</h2><p class="sub">Requests per second, geometric mean over each group's scenarios. Higher is faster.</p><div class="card">{groups}</div></section>
<section><h2>Scenario by scenario</h2><p class="sub">On the left how many requests per second, on the right how long they took, with 64 clients sending nonstop. Hover over or focus a row for more.</p>{KEY}{charts}</section>
<section><h2>Fast pages next to slow requests</h2><p class="sub">200 requests per second for every application, 5% of them slow. These are the response times of the fast pages that succeeded, in ms.</p>{KEY}<div class="two">{steady}</div></section>
<section><h2>CPU and memory</h2><p class="sub">Less is better.</p><div class="two">{resources}</div></section>
<section><h2>All numbers</h2><p class="sub">Open a scenario for its table. In the steady scenarios these are the fast pages only. Memory is the average during the scenario.</p><div class="card">{numbers}</div></section>
<section><h2>Failed requests</h2>{"<ul class=notes>" + "".join(f"<li>{x}</li>" for x in failed) + "</ul>" if failed else "<p class=sub>None.</p>"}</section>
<section><p class="sub">Raw numbers: <a href="results-{s['id']}.json">results-{s['id']}.json</a></p></section>""")


overview()
for server in SERVERS:
    single(server)
