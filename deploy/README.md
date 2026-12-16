# Server setup

Three machines in one availability zone, all with fixed performance (not `t3`/`t4g`):

| Machine | Runs | Reachable from |
|---|---|---|
| Application server | nginx and all the applications | Load test server: ports 8081–8088, 9300 |
| Database (Amazon RDS, MySQL 8.4) | The `bench` database | Application server only |
| Load test server | `lbench`, which also plays the payment service | Application server: port 9400 |

Only one application gets load at a time; the others sit idle, but keep their memory. Give the application server 16 GB
(2 CPUs are enough): after `orders_report`, the PHP setups with 50 workers each hold over 5 GB together. On a smaller server, run `lbench`
with `--one-at-a-time`: it stops the applications that are not being tested.

## Database

- MySQL 8.4, Single-AZ, in the application server's zone. Not publicly accessible.
- Initial database name `bench`, master user `bench`. The password may not contain `'` or `\`.
- Automated backups off (retention 0): the data can be generated again, and backups turn on the binary log.
- The default parameters are fine on an 8 GB instance: the buffer pool holds the whole dataset. `max_connections` has to
  be at least 450.
- No application encrypts its connection, so that none does more work than the others. If the parameter group has
  `require_secure_transport` on, turn it off.

## Application server

Ubuntu 24.04, with this repository in `/srv/bench`:

```sh
sudo git clone https://github.com/irfanm96/laravel-php-go-rust-bench-v2 /srv/bench
sudo /srv/bench/deploy/setup-app.sh
```

It asks for the database and the private addresses, then installs everything, builds the applications, generates the data
and checks that every application answers. Run it again after a change:

```sh
sudo -u bench git -C /srv/bench pull && sudo /srv/bench/deploy/setup-app.sh
```

What it sets up:

- **The same PHP 8.5 for all PHP setups.** PHP-FPM (Laravel and Symfony), Swoole and RoadRunner use the one from the `ondrej/php` repository.
  FrankenPHP brings its own thread-safe build, from the package repository its documentation names.
- Go, Node.js, Composer and RoadRunner in fixed versions, checked against their checksums (`lib.sh`).
- One systemd service per application, all running as the user `bench`, behind nginx. Swoole is loaded in its own service
  only.
- `agent.py` on port 9300, which reports each application's memory and CPU. It reads them from the services' control
  groups, so all of an application's processes count, and shared memory counts once.
- Its answers, the token and the application key are in `/etc/bench/setup.env`, readable by root only. Delete that file to
  be asked again.

Logs: `journalctl -u bench-go` (or `bench-php`, `bench-frankenphp`, `bench-swoole`, `bench-roadrunner`, `bench-symfony`, `bench-rust`).

## Load test server

Ubuntu 24.04, with this repository anywhere:

```sh
git clone https://github.com/irfanm96/laravel-php-go-rust-bench-v2 bench && cd bench
sudo deploy/setup-load.sh
```

It asks for the token of the application server, builds `lbench`, writes the settings to `bench.env`, and runs the
correctness check.

## One pool or two?

`bench-php-pools` is the same PHP application with its 50 workers in two pools: nginx sends the slow requests to 8 of
them, so they cannot take the other 42. It answers on port 8085:

```sh
sudo systemctl enable --now bench-php-pools
./lbench run --runs 3 --scenarios steady,steady_sales_live,steady_orders_report,steady_payment,steady_outage \
  --app php=http://10.0.0.10:8081 --app php-pools=http://10.0.0.10:8085
```

The first line is for the application server, the second for the load test server.

Compare the two on the steady scenarios
only: flat out, the slow pool simply has fewer workers.
