# bench-symfony

Symfony 8 on PHP-FPM: the Symfony side of laravel-php-go-rust-bench (see `../SPEC.md`). It uses the tables and the data the
Laravel application (`../php`) creates.

- **Database:** Doctrine DBAL, without the ORM. Every application sends the same SQL (`src/Bench/Sql.php`).
- **Inertia:** `nytodev/inertia-bundle`, a community bundle for Inertia v3.
- **No sessions, cookies or CSRF:** the other applications serve the same pages without them.
- **One environment, `prod`.** Settings are real environment variables; a `.env` file is not read.

## Deploying

| Step | Value |
|---|---|
| Install | `composer install --no-dev --optimize-autoloader` (also builds the cache in `var/`, which may be read-only afterwards) |
| Frontend build | `npm ci`, `npm run build` (builds `../frontend` into `public/build`) |
| Web server | nginx + PHP-FPM with `clear_env = no`, document root `public/` |
| Environment | `DB_HOST`, `DB_PORT`, `DB_DATABASE`, `DB_USERNAME`, `DB_PASSWORD`, `PAYMENTS_URL` |

## Locally

With the variables above exported and the data in place (`php artisan bench:seed` in `../php`):
`composer install`, `npm ci && npm run build`, `php -S 127.0.0.1:8000 -t public public/index.php`.
