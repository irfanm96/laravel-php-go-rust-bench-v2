# laravel-php-go-rust-bench v2

The same application on **Laravel (PHP-FPM)**, **Laravel Octane** (FrankenPHP, Swoole and RoadRunner), **Symfony (PHP-FPM)**,
**Laravel for Go** and **Laravel for Rust**: the same Inertia + React frontend, the same MySQL database, the same SQL. `lbench` load tests them one after
another and writes a comparison report.

The [first version](https://github.com/irfanm96/laravel-php-go-rust-bench) mostly measured the network, unoptimized
queries and a PHP-FPM with 5 workers. This one is built from the feedback on it.

## Results

**The full report, with charts: https://irfanm96.github.io/laravel-php-go-rust-bench-v2/**
(the pages and the raw numbers are in [`docs/`](docs)).

Compared with Laravel on PHP-FPM, requests per second, lowest and highest result over the t3.small,
m8g.medium and t3.xlarge (the t3.large is left out, see below):

| | Pages | API reads | API writes | Mixed traffic |
|---|---:|---:|---:|---:|
| Laravel · FrankenPHP | 1.5–1.8× | 1.9–2.0× | 0.9–1.9× | 1.5–1.8× |
| Laravel · Swoole | 1.3–1.5× | 1.5–1.7× | 1.3–1.6× | 1.3–1.4× |
| Laravel · RoadRunner | 1.0–1.2× | 1.2–1.3× | 1.0–1.2× | 1.0–1.2× |
| Symfony · PHP-FPM | 2.3–2.8× | 2.6–3.1× | 1.8–2.3× | 2.2–2.8× |
| Laravel for Go | 9.1–12× | 17–20× | 3.1–4.0× | 7.3–12× |
| Laravel for Rust | 12–15× | 25–27× | 3.7–4.9× | 9.0–14× |

- **Go and Rust handled the most requests** when the application server was the limit: 9–15 times as many pages, and
  3–5 times as many orders placed.
- **Octane increased Laravel's throughput by a smaller amount.** FrankenPHP and Swoole were ahead of RoadRunner, which
  also used the most memory.
- **Symfony was the fastest PHP application,** on PHP-FPM, without Octane.
- **Go and Rust were not better at everything.** While a slow database query ran next to fast pages, their slowest fast
  pages took longer than Laravel's on PHP-FPM.
- **A slow database query limited all applications equally.** The heaviest sales report (`sales_live`) reached about 8 requests per second in every
  application.

An order page (`order`), requests per second:

| | t3.small | m8g.medium | t3.large | t3.xlarge |
|---|---:|---:|---:|---:|
| Laravel · PHP-FPM | 297 | 374 | 246 | 669 |
| Laravel · FrankenPHP | 509 | 577 | 336 | 1,200 |
| Laravel · Swoole | 426 | 462 | 385 | 950 |
| Laravel · RoadRunner | 314 | 367 | 309 | 770 |
| Symfony · PHP-FPM | 840 | 860 | 689 | 1,769 |
| Laravel for Go | 3,691 | 4,633 | 3,636 | 7,100 |
| Laravel for Rust | 4,435 | 5,269 | 4,181 | 9,697 |

How these numbers were measured:

- **Servers:** t3.small (2 vCPU, 2 GB), m8g.medium (1 vCPU Graviton4, 4 GB), t3.large (2 vCPU, 8 GB) and t3.xlarge
  (4 vCPU, 16 GB), with 10, 20, 40 and 80 workers for each PHP application.
- **The database (Amazon RDS, MySQL 8.4, db.m7g.large) and the load test server (c7i.xlarge) were separate machines** in
  the same zone, reached over private addresses. Internet delay is left out, and neither used the application server's
  CPU. The time queries take is still in every number.
- **64 clients, 15 seconds of warm-up, 30 seconds per scenario, one run per server.** Differences of about 10% mean nothing.
- The servers were set up with a deployment tool, with 10–80 workers and HTTPS, not with the scripts in `deploy/` (50
  workers, plain HTTP). OPcache was in production mode and `php artisan optimize` had run. Go and Rust could open as many
  database connections as there were PHP workers.

Keep in mind:

- **The t3.large is left out of the ranges.** It was slower than the smaller t3.small, and we don't know why. Compare the
  applications there only with each other. Rust was measured there in a separate run a few hours later.
- **p99 is a rough size, not a ranking.** When Laravel on PHP-FPM was repeated on the t3.large, its median at 200 requests
  per second stayed at 14 ms and its p99 went from 62 to 536 ms.
- **FrankenPHP's writes on the m8g.medium (0.9×) come from a default.** On one CPU, Go runs code on one thread. With
  `GOMAXPROCS=4` it handled 44–66% more writes in a separate check.
- **The database limits the fastest results:** on the t3.xlarge, Go and Rust both stopped at about 2,900 searches per
  second with more than half of the server idle.

## What changed since v1

| v1 | v2 |
|---|---|
| Load from a laptop, 300 ms away: every fast page stopped at about 100 req/s | Load from a second server in the same region, over the private network |
| MySQL on the application server, sharing its CPU | MySQL on its own server (Amazon RDS) |
| `COUNT(*)`, `OFFSET` and `GROUP BY` over a million rows on every request | Stored totals, keyset pagination, a daily rollup, covering indexes |
| Slightly different SQL in each application | The same statements, word for word ([SPEC.md](SPEC.md)) |
| PHP-FPM defaults: 5 workers on demand | A fixed number of workers, OPcache without timestamp checks, persistent connections |
| No Octane | Octane on FrankenPHP, Swoole and RoadRunner, running the same PHP code |
| Laravel only | Symfony too, on PHP-FPM |
| Medians | p95 and p99 too, and `lbench` can repeat runs in rotating order (`--runs`) |
| – | Memory and CPU of each application |
| – | A page without the database (`catalog`), to compare the languages themselves |
| – | A fixed request rate (`--rate`), because most servers are not running flat out |
| Requests in flight when a test ended were dropped, which hid the slowest ones | They are waited for and counted |

In [v1](https://irfanm96.github.io/laravel-php-go-rust-bench/results.html), Go and Rust were only 4–10% ahead of PHP
overall, because the network and the database set the limit. Over the same ten scenarios they were 9–15 times as fast
here. Don't compare the requests per second of the two versions directly: the load, the queries and the database server
all changed.

The slow report of v1 is still there, as `sales_live`, next to two other kinds of slow.

## What is in here

| Path | What |
|---|---|
| `SPEC.md` | The contract every application implements: pages, JSON, SQL |
| `shared/schema.sql` | The schema (a copy lives in `php/database/bench-schema.sql`) |
| `frontend/` | The one React + Inertia v3 frontend, built by each application's own Vite config |
| `php/` | Laravel 13, served by PHP-FPM and by Octane; also generates the data and serves `/bench/*` |
| `symfony/` | Symfony 8 with Doctrine DBAL, served by PHP-FPM |
| `go/` | Laravel for Go 0.3 |
| `rust/` | Laravel for Rust 0.3 |
| `cli/` | `lbench`, the load tester (one Go binary, no dependencies) |
| `deploy/` | The server setup: nginx, PHP-FPM, systemd units, database settings |

## The data

A small shop: 50 categories, 50,000 products, 200,000 customers, 1,000,000 orders and about 4,000,000 order items. It
is generated by SQL alone and is the same every time. Before each application's turn, `lbench` deletes the orders the
last one placed and restores the stock, so each starts from the same data.

## Scenarios

| Group | Scenario | What it does |
|---|---|---|
| No database | `up` | Plain text: the framework and network floor |
| | `catalog` | Builds, filters, sorts and groups 500 products in memory, answers JSON |
| Pages (database reads) | `dashboard` | Stored totals and the latest 10 orders |
| | `products` | 25 products after any point in the list |
| | `search` | Product name prefix search |
| | `order` | One order with its customer and items |
| | `order_html` | The same as a first visit: the full HTML page |
| | `sales` | Revenue per day for 7–90 days, from the daily rollup |
| JSON API: database read | `customer` | A customer with order count and lifetime value |
| JSON API: database write | `create_order` | Places an order with 1–5 items in a transaction |
| Mixed traffic | `mixed` | 30% order, 20% products, 15% customer, 10% each of search, dashboard and create_order, 5% sales |
| Slow requests | `sales_live` | Slow **in the database**: the sales report without the rollup |
| | `orders_report` | Slow **in the application**: reads 20,000 orders and groups them in code |
| | `payment` | Slow **elsewhere**: waits 200 ms for another service |
| Fast pages next to slow requests | `steady` | `mixed` at 200 requests per second: what the next ones compare to |
| | `steady_sales_live`, `steady_orders_report`, `steady_payment` | The same, with 5% of the requests replaced by a slow one |
| | `steady_outage` | The same, and the other service takes 5 seconds: it has a bad day |

The last group answers the question that matters for most applications: what happens to the fast pages while something
is slow? It sends a fixed number of requests per second, and reports the fast pages and the slow requests separately.

## Running it

Set up the servers as in [deploy/README.md](deploy/README.md): one script for the application server, one for the load
test server. Then, on the load test server:

```sh
. ./bench.env                                  # written by setup-load.sh: addresses and token
./cli/lbench check                             # do all applications return the same data?
./cli/lbench run --runs 3 --concurrency 64     # everything (about 3.5 hours)
```

The report goes to `results/<time>/` as `report.html`, `report.md` and `results.json`. It contains no addresses or host
names. `lbench` with no arguments lists every flag.

## Reading the results

- **In a report of several runs, bold means faster in every run.** Without bold, the runs overlap: call it a tie.
- **Check that the database was not the limit.** If its CPU is close to 100%, the scenario measures MySQL.
- **Check the load test server too.** If its CPU is close to 100%, the scenario measures `lbench`.
- **The PHP versions have to match.** FrankenPHP brings its own PHP; the others use the server's. `lbench` reports a
  difference as a problem.
- **The workers decide the waiting scenarios.** PHP, as set up by `deploy/`, keeps a worker busy while it waits: 50 workers and
  200 ms are at most 250 payments per second. In `steady_outage`, 10 payments per second wait 5 seconds, which takes all
  50. That is on purpose, to show the edge: half the rate leaves the fast pages alone, and more workers move the limit, at
  the cost of memory. Laravel for Go and Laravel for Rust do not hold a worker while they wait.
- **All applications use plain SQL, no ORM.** With Eloquent, Laravel does more work per row than shown here; so does
  Symfony with the Doctrine ORM.
- **Compare Symfony with Laravel on PHP-FPM.** It runs on PHP-FPM only, so Octane's numbers say nothing about the two
  frameworks. Symfony has no Inertia adapter of its own; this uses the community's `nytodev/inertia-bundle`.
- The frameworks for Go and Rust are new (0.3). Results say something about these versions, not about the languages'
  other frameworks.
