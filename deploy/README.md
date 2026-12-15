# Server setup

Three machines in one availability zone, all with fixed performance (not `t3`/`t4g`):

| Machine | Runs | Reachable from |
|---|---|---|
| Application server | nginx and all the applications | Load test server: ports 8081–8087, 9300 |
| Database (Amazon RDS, MySQL 8.4) | The `bench` database | Application server only |
| Load test server | `lbench`, which also plays the payment service | Application server: port 9400 |

Only one application gets load at a time; the others sit idle.

## Database

- Single-AZ, in the application server's zone. Not publicly accessible.
- Automated backups off (retention 0): the data can be generated again, and backups turn on the binary log.
- The default buffer pool (75% of the memory) holds the whole dataset on an 8 GB instance.
- The connections are unencrypted for every application, over the private network. If the parameter group has
  `require_secure_transport` on, turn it off.
- Create the database `bench` and a user with all privileges on it.

## Application server

The units expect this repository in `/srv/bench`, a system user `bench` that owns it, PHP with FPM at
`/usr/sbin/php-fpm`, and `frankenphp` and `rr` (RoadRunner) in the `PATH`, and the Swoole
extension for the same PHP. **PHP-FPM and FrankenPHP need the same PHP minor version**
(`php-fpm -v`, `frankenphp version`).

```sh
cd /srv/bench/php  && composer install --no-dev --optimize-autoloader && npm ci && npm run build
cd /srv/bench/go   && npm ci && npm run build && go build -trimpath -o app .
cd /srv/bench/rust && npm ci && npm run build && cargo build --release
```

Environment files:

- `php/.env`: `APP_ENV=production`, `APP_DEBUG=false`, `APP_KEY`, `LOG_LEVEL=warning`, `SESSION_DRIVER=array`,
  `CACHE_STORE=file`, `QUEUE_CONNECTION=sync`, `DB_*`, and `BENCH_TOKEN`, a long random value.
- `go/.env` and `rust/.env`: `APP_ENV=production`, `APP_DEBUG=false`, `APP_KEY`, `LOG_LEVEL=warning`,
  `SERVER_HOST=127.0.0.1`, `SERVER_PORT` (8003 for Go, 8004 for Rust), `DB_MAX_CONNECTIONS=50`,
  `DATABASE_URL=mysql://USER:PASSWORD@HOST:3306/bench`, and `APP_URL`: the address `lbench` uses, such as
  `http://10.0.0.10:8083`. Other hosts get a 400.
- All three: `PAYMENTS_URL=http://10.0.0.20:9400`, the load test server's private address (`lbench run --payments`).

Then:

```sh
cd /srv/bench/php && php artisan optimize && php artisan bench:seed      # a few minutes, once
sudo cp /srv/bench/deploy/nginx.conf /etc/nginx/conf.d/bench.conf
sudo cp /srv/bench/deploy/systemd/*.service /etc/systemd/system/
echo 'net.core.somaxconn = 4096' | sudo tee /etc/sysctl.d/90-bench.conf && sudo sysctl --system
sudo sed -i 's/worker_connections .*;/worker_connections 8192;/' /etc/nginx/nginx.conf      # waiting requests add up
sudo systemctl daemon-reload
sudo systemctl enable --now bench-php bench-frankenphp bench-swoole bench-roadrunner bench-go bench-rust
sudo nginx -t && sudo systemctl reload nginx
```

After a change to the code or an `.env`: `php artisan optimize`, then restart the units.

### Memory and CPU

`lbench agent` reads them from each unit's control group, so all of an application's processes count and shared memory
counts once. Let it listen on the private address:

```sh
BENCH_TOKEN=… ./lbench agent --listen 10.0.0.10:9300 --unit php=bench-php.service --unit frankenphp=bench-frankenphp.service \
  --unit swoole=bench-swoole.service --unit roadrunner=bench-roadrunner.service \
  --unit go=bench-go.service --unit rust=bench-rust.service
```

## One pool or two?

`bench-php-pools` is the same PHP application with its 50 workers in two pools: nginx sends the slow requests to 8 of
them, so they cannot take the other 42. It answers on port 8085:

```sh
sudo systemctl enable --now bench-php-pools
./lbench run --runs 3 --scenarios steady,steady_sales_live,steady_orders_report,steady_payment,steady_outage \
  --app php=http://10.0.0.10:8081 --app php-pools=http://10.0.0.10:8085
```

With the agent running, also give it `--unit php-pools=bench-php-pools.service`. Compare the two on the steady scenarios
only: flat out, the slow pool simply has fewer workers.
