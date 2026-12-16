# laravel-php-go-rust-bench v2: the contract all applications implement

Four code bases serve the **same pages and endpoints** from the **same MySQL database** with the **same Inertia
(React) frontend**:

| Directory | Framework |
|---|---|
| `php/` | Laravel 13, on PHP-FPM and on Octane (FrankenPHP, Swoole, RoadRunner) |
| `symfony/` | Symfony 8 with Doctrine DBAL, on PHP-FPM |
| `go/` | Laravel for Go (`go.laravel.com` v0.3.x) |
| `rust/` | Laravel for Rust (`laravel-rust` 0.3.x, features `inertia` + `database-mysql`) |

`frontend/` holds the one React + Inertia frontend. Each application builds it with its own Vite config (entry
`../frontend/src/app.tsx`) into its own `public/build`. `shared/schema.sql` is the schema. `cli/` is the load tester.

Responses must be **byte-for-byte equivalent JSON** (same keys, same order of rows, same value types) so the
benchmark can check that every application returns the same data. Keys are `snake_case`; integers are JSON numbers;
dates are strings `YYYY-MM-DD HH:MM:SS` (DATETIME as stored, no time zone conversion); money is integer cents.

## Database

- Connection: PHP reads `DB_HOST`, `DB_PORT`, `DB_DATABASE`, `DB_USERNAME`, `DB_PASSWORD`. Go and Rust read
  `DATABASE_URL` = `mysql://USER:PASSWORD@HOST:PORT/DATABASE`.
- Connections: at most `DB_MAX_CONNECTIONS` for Go and Rust (default 20), one persistent connection per worker for PHP.
  The benchmark gives every application the same number.
- **Every application sends the same statements, word for word.** `php/app/Bench/Sql.php` lists them. No ORM.
- A transaction is tried up to 3 times when it hits a deadlock.
- Tables: see `shared/schema.sql`. `table_counts` holds row totals and `daily_sales` one row per finished day.
- Data (seeded once by the PHP app, deterministic, no randomness):
  50 categories, 50,000 products, 200,000 customers, 1,000,000 orders, about 4,000,000 order items. Every id starts at 1
  and is contiguous. Orders are dated in the two years before the **anchor date `2026-12-01 00:00:00`**.

## Pages (Inertia)

Inertia **v3** everywhere (`@inertiajs/react` ^3; the frameworks' current Inertia support). A normal GET answers the
HTML page with the Vite tags and the page object the way Inertia v3 renders it (`<script data-page="app"
type="application/json">{…}</script>` plus the `<div id="app">` root; whatever the framework's Inertia v3 adapter
emits, as long as `@inertiajs/react` v3 boots from it). With `X-Inertia: true` and the current `X-Inertia-Version`, it answers the
page object as JSON with `X-Inertia: true`; a stale version answers **409** with `X-Inertia-Location`, as Inertia
requires. The page object is `{"component", "props", "url", "version"}`; `props` always contains `app` (below) and
`errors: {}` may be present (it is ignored by the comparison).

`props.app` = `{"name": "php" | "frankenphp" | "swoole" | "roadrunner" | "symfony" | "go" | "rust", "framework": "<human-readable framework and version>"}`.

### `GET /` → component `Dashboard`
```json
{"app": {…}, "counts": {"products": 50000, "customers": 200000},
 "latest_orders": [{"id": 1000000, "customer_name": "…", "status": "paid", "total_cents": 12345, "created_at": "…"}]}
```
`counts`: from `table_counts`. `latest_orders`: the 10 orders with the highest id,
joined to `customers` for the name, highest id first.

### `GET /products?q=TEXT&after_id=N&after_name=TEXT` → component `Products/Index`
```json
{"app": {…}, "q": "",
 "products": {"data": [{"id": 1, "sku": "SKU-000001", "name": "…", "category": "…", "price_cents": 999, "stock": 10}],
              "per_page": 25, "total": 50000, "next": {"id": 25, "name": "…"}}}
```
The 25 products after a cursor (keyset pagination), joined to `categories` for `category`.

- Without `q`: ordered by id, starting after `after_id` (default 0). `total` comes from `table_counts`.
- With `q` (trimmed): names starting with that literal text, ordered by name and id, starting after
  (`after_name`, `after_id`). `total` is `null`.
- `next` is the last product of the page when there are more, otherwise `null`.

### `GET /orders/{id}` → component `Orders/Show`
```json
{"app": {…},
 "order": {"id": 1, "status": "paid", "total_cents": 4200, "created_at": "2025-01-01 10:00:00",
           "customer": {"id": 1, "name": "…", "email": "…", "city": "…"},
           "items": [{"product_id": 1, "sku": "SKU-000001", "name": "…", "quantity": 2, "unit_price_cents": 2100}]}}
```
`items` ordered by `order_items.id`. An unknown id answers **404**.

### `GET /reports/sales?days=N` → component `Reports/Sales`
```json
{"app": {…}, "days": 30, "rows": [{"day": "2026-11-01", "orders": 1370, "revenue_cents": 123456789}]}
```
`days` 1–365, default 30 (out of range → clamped): the N days before the anchor, ascending, from `daily_sales`. Never
`NOW()`: the anchor keeps results identical.

### `GET /reports/sales/live?days=N` → component `Reports/Sales`
The same answer, computed from `orders` on every request. Slow on purpose.

## JSON API (no CSRF, no session)

### `GET /api/catalog?page=N`
No database. `page` 1–100, default 1 (clamped). Builds products `(page - 1) * 500 + 1` to `page * 500` with the formulas
of the seeded data, keeps those with a stock of at least 200, sorts them by price and id, and groups them by category.
```json
{"page": 1, "total": 301, "data": [… the first 100 products …],
 "categories": [{"category": "…", "products": 8, "value_cents": 123}]}
```
`value_cents` is Σ price × stock; `categories` is sorted by name.

### `GET /api/reports/orders?page=N`
Slow on purpose, in the application. `page` 1–50, default 1 (clamped). Reads the 20,000 orders with ids
`(page - 1) * 20000 + 1` to `page * 20000` in one query and groups them **in code**, not in SQL.
```json
{"page": 1, "orders": 20000, "revenue_cents": 123,
 "statuses": [{"status": "paid", "orders": 1, "revenue_cents": 123}],
 "months": [{"month": "2026-01", "orders": 1, "revenue_cents": 123}],
 "customers": [{"customer_id": 1, "orders": 1, "revenue_cents": 123}]}
```
`statuses` and `months` are sorted by name; `customers` is the 10 with the most revenue, then the lowest id.

### `GET /api/payments/{id}`
Waits for another service. No database. Calls `GET {PAYMENTS_URL}/payments/{id}` with the framework's own HTTP client and
its default settings; that answers `{"id": 1, "status": "paid", "amount_cents": 123}` after a while. `lbench` plays the
service and decides how long it takes. Answers `{"order_id": 1, "status": "paid", "amount_cents": 123}`.

### `GET /api/customers/{id}`
```json
{"id": 1, "name": "…", "email": "…", "city": "…", "orders_count": 5, "lifetime_cents": 99999}
```
`orders_count` and `lifetime_cents` (`COALESCE(SUM(total_cents), 0)`) over the customer's orders. Unknown id → **404**
`{"message": "Not found."}`.

### `POST /api/orders`
Body `{"customer_id": 1, "items": [{"product_id": 1, "quantity": 2}]}` (1–10 items, quantity 1–20, ids must exist).
1. Before the transaction: check that the customer exists and read the products' `price_cents`.
2. In **one transaction**: insert the order (`status` `paid`, `total_cents` = Σ price × quantity, `created_at` = the
   anchor date, so reruns stay comparable), insert the items with that unit price, and take all quantities off the
   stock with one `UPDATE`. Its products are sorted by id, so two orders never wait on each other. The stock may go
   below zero.

Answers **201** `{"id": <new id>, "total_cents": <total>}`. Invalid input → **422** `{"message": "…"}`.

### `GET /up`
`200` with body `ok` (text/plain). No database access: it measures the framework alone.

## Benchmark control (PHP app only)

Enabled only when `BENCH_TOKEN` is set; every request needs the header `X-Bench-Token: <BENCH_TOKEN>`, otherwise
**404**. All JSON.

- `GET /bench/info` → `{"seeded": bool, "counts": {"categories", "products", "customers", "orders", "order_items"}}`.
- `POST /bench/seed/step[?restart=1]` → generates the data a step at a time. The client calls it until `done`.
- `POST /bench/reset/step` → deletes the orders placed since seeding in chunks, then restores the stock and the
  `AUTO_INCREMENT` counters and runs `ANALYZE TABLE`. The client calls it until `done`.

Both answer `{"done": bool, "progress": 0.0–1.0, "step": "…"}`. `php artisan bench:install`, `bench:seed` and
`bench:reset` do the same from the command line.

## Where each app listens

Every application sits behind the same nginx (`deploy/nginx.conf`): PHP-FPM (Laravel and Symfony) over a socket; Octane, Go and Rust as
long-running services on a local port.
