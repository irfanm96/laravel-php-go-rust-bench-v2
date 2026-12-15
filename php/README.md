# bench-php

Laravel 13 on PHP-FPM and on Octane: the PHP side of laravel-php-go-rust-bench (see `../SPEC.md`). It also owns the data: it creates the
schema, generates the data and resets it for the load tester.

No sessions, cookies or CSRF (the Go and Rust apps serve the same pages without them). Pages go through Inertia
(`app/Http/Middleware/HandleInertiaRequests.php`), `/api/*` is plain JSON, `/bench/*` needs `X-Bench-Token`.

## Deploying

| Step | Value |
|---|---|
| Install | `composer install --no-dev --optimize-autoloader` |
| Frontend build | `npm ci`, `npm run build` (builds `../frontend` into `public/build`) |
| Schema | `php artisan bench:install` (creates the tables when missing; there are no Laravel migrations) |
| Database | `DB_*` for the shared `bench` MySQL database |
| Web server | nginx + PHP-FPM, document root `public/` |
| Environment | `APP_ENV=production`, `APP_DEBUG=false`, `BENCH_TOKEN=<long random>`, `SESSION_DRIVER=array`, `CACHE_STORE=file`, `QUEUE_CONNECTION=sync`, `LOG_LEVEL=warning` |

The data is generated on the first `lbench run` (or `php artisan bench:seed` on the server): about a minute on a
laptop, a few minutes on a small server.

## Commands

- `php artisan bench:install`: the tables (idempotent)
- `php artisan bench:seed [--force]`: generate the data when missing
- `php artisan bench:reset`: undo what a load test wrote

## Endpoints for the load tester

- `GET /bench/info`: row counts, and whether the data is complete
- `POST /bench/seed/step[?restart=1]`: one step of generating the data (call until `done`)
- `POST /bench/reset/step`: one step of undoing what a run wrote (call until `done`)

## Locally

`.env` with `DB_*` for a MySQL database, then `php artisan bench:seed`, `npm ci && npm run build`,
`php artisan serve`.
