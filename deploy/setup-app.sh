#!/usr/bin/env bash
# Sets up the application server: Ubuntu 24.04, this repository in /srv/bench.
#
#   sudo /srv/bench/deploy/setup-app.sh
#
# It asks for the database and the two private addresses once, keeps the answers in /etc/bench/setup.env (root only),
# and can be run again at any time, for example after a git pull.
set -euo pipefail

ROOT=/srv/bench
SAVED=/etc/bench/setup.env
PHP=8.5
FRANKENPHP_KEY=71531E1582BE72B3E0479B8BC290E47D98B7D254

cd "$(dirname "$0")/.."
[ "$PWD" = "$ROOT" ] || { echo "ERROR: the repository must be in $ROOT, not $PWD" >&2; exit 1; }
. deploy/lib.sh
check_system
export DEBIAN_FRONTEND=noninteractive

as_bench() { runuser -u bench -- env HOME=/var/lib/bench PATH="/opt/node/bin:/opt/go/bin:/usr/local/bin:/usr/bin:/bin" "$@"; }

# ---------------------------------------------------------------------------------------------------------- questions
install -d -m 700 /etc/bench
# shellcheck disable=SC1090
[ -f "$SAVED" ] && . "$SAVED"
ask APP_IP "Private address of this server" "$(hostname -I | awk '{print $1}')"
ask LOAD_IP "Private address of the load test server"
ask DB_HOST "Database host (the RDS endpoint)"
ask DB_USER "Database user" bench
ask DB_PASSWORD "Database password" "" secret
case "$DB_PASSWORD" in *\'*|*\\*|*$'\n'*) fail "the database password may not contain ' or \\" ;; esac
BENCH_TOKEN=${BENCH_TOKEN:-$(openssl rand -hex 32)}
APP_KEY=${APP_KEY:-base64:$(openssl rand -base64 32)}
(umask 077; for v in APP_IP LOAD_IP DB_HOST DB_USER DB_PASSWORD BENCH_TOKEN APP_KEY; do printf '%s=%q\n' "$v" "${!v}"; done > "$SAVED")

# ----------------------------------------------------------------------------------------------------------- packages
say "Packages"
systemctl mask --quiet frankenphp.service   # the package would start its own web server on port 80
apt-get update -q
apt-get install -qy software-properties-common curl git gnupg xz-utils build-essential pkg-config nginx rustup
ls /etc/apt/sources.list.d/ondrej-ubuntu-php* >/dev/null 2>&1 || add-apt-repository -y ppa:ondrej/php

curl -fsSL https://pkg.henderkes.com/api/packages/85/debian/repository.key -o /tmp/frankenphp.asc
gpg --show-keys --with-colons /tmp/frankenphp.asc | grep -q "^fpr:.*:$FRANKENPHP_KEY:" || fail "the FrankenPHP repository has another key than expected"
install -D -m 644 /tmp/frankenphp.asc /etc/apt/keyrings/frankenphp.asc
echo "deb [signed-by=/etc/apt/keyrings/frankenphp.asc] https://pkg.henderkes.com/api/packages/85/debian php-zts main" \
  > /etc/apt/sources.list.d/frankenphp.list
printf 'Package: *\nPin: origin pkg.henderkes.com\nPin-Priority: -1\n\nPackage: frankenphp php-zts php-zts-*\nPin: origin pkg.henderkes.com\nPin-Priority: 500\n' \
  > /etc/apt/preferences.d/frankenphp

apt-get update -q
apt-get install -qy php$PHP-{fpm,cli,mysql,mbstring,xml,curl,zip,bcmath,intl,swoole} \
  frankenphp php-zts-{cli,pdo-mysql,curl,zip,bcmath,intl}
update-alternatives --set php /usr/bin/php$PHP
# Swoole is loaded by its own service only (deploy/php/swoole), not by PHP-FPM or RoadRunner.
phpdismod -v $PHP swoole
systemctl disable --now --quiet php$PHP-fpm.service   # Ubuntu's own pool; the benchmark runs its own

say "Tools"
install_go
if [ "$(/opt/node/bin/node -v 2>/dev/null)" != "v$NODE_VERSION" ]; then
  fetch "https://nodejs.org/dist/v$NODE_VERSION/node-v$NODE_VERSION-linux-$NODE_ARCH.tar.xz" "$NODE_SHA" /tmp/node.tar.xz
  rm -rf /opt/node && mkdir /opt/node && tar -xJf /tmp/node.tar.xz -C /opt/node --strip-components=1 && rm /tmp/node.tar.xz
fi
fetch "https://getcomposer.org/download/$COMPOSER_VERSION/composer.phar" "$COMPOSER_SHA" /usr/local/bin/composer
chmod 755 /usr/local/bin/composer
fetch "https://github.com/roadrunner-server/roadrunner/releases/download/v$RR_VERSION/roadrunner-$RR_VERSION-linux-$ARCH.tar.gz" "$RR_SHA" /tmp/rr.tar.gz
tar -xzf /tmp/rr.tar.gz -C /tmp && install -m 755 "/tmp/roadrunner-$RR_VERSION-linux-$ARCH/rr" /usr/local/bin/rr
rm -rf /tmp/rr.tar.gz "/tmp/roadrunner-$RR_VERSION-linux-$ARCH"

# -------------------------------------------------------------------------------------------------------- environment
say "Settings"
id bench >/dev/null 2>&1 || useradd --system --home-dir /var/lib/bench --create-home --shell /usr/sbin/nologin bench
chown -R bench:bench "$ROOT"

# No encryption to the database, for every application: Laravel for Rust would use it whenever the server offers it,
# the others would not.
DB_URL=$(DB_USER="$DB_USER" DB_PASSWORD="$DB_PASSWORD" DB_HOST="$DB_HOST" python3 -Ic 'import os, urllib.parse as u
e = os.environ
print("mysql://%s:%s@%s:3306/bench" % (u.quote(e["DB_USER"], safe=""), u.quote(e["DB_PASSWORD"], safe=""), e["DB_HOST"]))')
write_env() { (umask 077; cat > "$1"); chown bench:bench "$1"; }
common() { printf 'APP_ENV=production\nAPP_DEBUG=false\nAPP_KEY=%s\nAPP_URL=http://%s:%s\nLOG_LEVEL=warning\nPAYMENTS_URL=http://%s:9400\n' "$APP_KEY" "$APP_IP" "$1" "$LOAD_IP"; }
{
  common 8081
  printf "APP_NAME=bench\nLOG_CHANNEL=single\nSESSION_DRIVER=array\nCACHE_STORE=file\nQUEUE_CONNECTION=sync\nBENCH_TOKEN=%s\n" "$BENCH_TOKEN"
  printf "DB_CONNECTION=mysql\nDB_HOST=%s\nDB_PORT=3306\nDB_DATABASE=bench\nDB_USERNAME='%s'\nDB_PASSWORD='%s'\n" "$DB_HOST" "$DB_USER" "$DB_PASSWORD"
} | write_env php/.env
printf "DB_HOST=%s\nDB_PORT=3306\nDB_DATABASE=bench\nDB_USERNAME='%s'\nDB_PASSWORD='%s'\nPAYMENTS_URL=http://%s:9400\n" \
  "$DB_HOST" "$DB_USER" "$DB_PASSWORD" "$LOAD_IP" | write_env symfony/.env   # read by its systemd unit
{
  common 8083
  printf "APP_NAME=bench\nLOG_CHANNEL=stderr\nSERVER_HOST=127.0.0.1\nSERVER_PORT=8003\nDB_MAX_CONNECTIONS=50\nDATABASE_URL='%s'\n" "$DB_URL"
} | write_env go/.env
{
  common 8084
  printf "APP_NAME=bench\nLOG_CHANNEL=stderr\nSERVER_HOST=127.0.0.1\nSERVER_PORT=8004\nDB_MAX_CONNECTIONS=50\nDATABASE_URL='%s?ssl-mode=disabled'\n" "$DB_URL"
} | write_env rust/.env

say "Database"
DB_HOST="$DB_HOST" DB_USER="$DB_USER" DB_PASSWORD="$DB_PASSWORD" php$PHP -r '
try {
    $db = new PDO("mysql:host=".getenv("DB_HOST").";dbname=bench", getenv("DB_USER"), getenv("DB_PASSWORD"), [PDO::ATTR_TIMEOUT => 10]);
} catch (PDOException $e) {
    fwrite(STDERR, $e->getMessage()."\n");
    exit(1);
}
[$version, $max, $pool] = $db->query("SELECT VERSION(), @@max_connections, @@innodb_buffer_pool_size")->fetch(PDO::FETCH_NUM);
printf("MySQL %s, %d connections, buffer pool %.1f GB\n", $version, $max, $pool / 2 ** 30);
if ($max < 450) {
    fwrite(STDERR, "max_connections must be at least 450: 7 applications with 50 each, and the second PHP-FPM setup\n");
    exit(1);
}' || fail "the database is not ready (is there a database named bench, and does its security group let this server in?)"

# ------------------------------------------------------------------------------------------------------------- builds
say "Building the PHP application"
(cd php && as_bench composer install --no-dev --optimize-autoloader --no-interaction --no-progress --ignore-platform-req=ext-swoole \
  && as_bench npm ci --no-audit --no-fund && as_bench npm run build && as_bench php$PHP artisan optimize)
say "Building the Symfony application"
(cd symfony && as_bench composer install --no-dev --optimize-autoloader --no-interaction --no-progress \
  && as_bench npm ci --no-audit --no-fund && as_bench npm run build)
say "Building the Go application"
(cd go && as_bench npm ci --no-audit --no-fund && as_bench npm run build && as_bench go build -trimpath -buildvcs=false -o app .)
say "Building the Rust application (the slow one: 5 to 10 minutes)"
(cd rust && as_bench npm ci --no-audit --no-fund && as_bench npm run build && as_bench cargo build --release --locked)
# ----------------------------------------------------------------------------------------------------------- services
say "Services"
printf 'net.core.somaxconn = 4096\nnet.ipv4.tcp_max_syn_backlog = 4096\nnet.ipv4.ip_local_port_range = 10240 65535\n' > /etc/sysctl.d/90-bench.conf
sysctl -q -p /etc/sysctl.d/90-bench.conf
rm -f /etc/nginx/sites-enabled/default
cp deploy/nginx.conf /etc/nginx/conf.d/bench.conf
sed -i 's/worker_connections .*;/worker_connections 8192;/' /etc/nginx/nginx.conf
grep -q '^worker_rlimit_nofile' /etc/nginx/nginx.conf || sed -i '1i worker_rlimit_nofile 65536;' /etc/nginx/nginx.conf
nginx -t -q

printf 'BENCH_TOKEN=%s\nAPP_IP=%s\n' "$BENCH_TOKEN" "$APP_IP" | (umask 077; cat > /etc/bench/agent.env)
cp deploy/systemd/*.service /etc/systemd/system/
systemctl daemon-reload
UNITS="bench-php bench-frankenphp bench-swoole bench-roadrunner bench-symfony bench-go bench-rust bench-agent"
systemctl enable --quiet $UNITS nginx
systemctl restart $UNITS nginx
systemctl is-active --quiet bench-php-pools && systemctl restart bench-php-pools

say "Data (a few minutes, only the first time)"
(cd php && as_bench php$PHP artisan bench:seed)

# -------------------------------------------------------------------------------------------------------------- check
say "Check"
bad=0
for app in php:8081 frankenphp:8082 swoole:8086 roadrunner:8087 symfony:8088 go:8083 rust:8084; do
  code=000
  for _ in $(seq 30); do
    code=$(curl -s -o /dev/null -m 10 -w '%{http_code}' "http://$APP_IP:${app#*:}/orders/1" || true)
    [ "$code" = 200 ] && break
    sleep 1
  done
  printf '  %-11s port %s  %s\n' "${app%:*}" "${app#*:}" "$code"
  [ "$code" = 200 ] || { bad=1; journalctl -u "bench-${app%:*}" -n 15 --no-pager; }
done
[ $bad = 0 ] || fail "not every application answers (their last log lines are above)"
echo "  PHP: $(php$PHP -r 'echo PHP_VERSION;') (PHP-FPM, Symfony, Swoole, RoadRunner), $(php-zts -r 'echo PHP_VERSION;') (FrankenPHP)"
free -m | awk '/^Mem/{printf "  Memory: %d of %d MB used, %d MB available\n", $3, $2, $7}'

cat <<DONE

Ready. On the load test server, run setup-load.sh. It asks for:
  - the private address of this server: $APP_IP
  - the token; show it with:  sudo grep BENCH_TOKEN $SAVED
DONE
