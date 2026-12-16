#!/usr/bin/env bash
# Sets up the load test server: Ubuntu 24.04, this repository anywhere.
#
#   sudo deploy/setup-load.sh
#
# Writes bench.env next to the README, with everything lbench needs.
set -euo pipefail
cd "$(dirname "$0")/.."
. deploy/lib.sh
check_system
OWNER=$(stat -c %U .)

[ -f bench.env ] && echo "bench.env exists: it is replaced"
ask LOAD_IP "Private address of this server" "$(hostname -I | awk '{print $1}')"
ask APP_IP "Private address of the application server"
ask BENCH_TOKEN "Token (on the application server: sudo grep BENCH_TOKEN /etc/bench/setup.env)" "" secret
BENCH_TOKEN=${BENCH_TOKEN#BENCH_TOKEN=}

say "lbench"
apt-get update -q && DEBIAN_FRONTEND=noninteractive apt-get install -qy curl tmux
install_go
(cd cli && HOME=/root /opt/go/bin/go build -trimpath -buildvcs=false -o lbench .)
chown "$OWNER" cli/lbench

say "Settings"
printf 'net.core.somaxconn = 4096\nnet.ipv4.ip_local_port_range = 10240 65535\n' > /etc/sysctl.d/90-bench.conf
sysctl -q -p /etc/sysctl.d/90-bench.conf
a=http://$APP_IP
(umask 077; cat > bench.env <<ENV
ulimit -n 65536 2>/dev/null || ulimit -n \$(ulimit -Hn)
export BENCH_TOKEN=$BENCH_TOKEN
export BENCH_CONTROL=$a:8081
export BENCH_AGENT=$a:9300
export BENCH_PAYMENTS=$LOAD_IP:9400
export BENCH_APPS=php=$a:8081,frankenphp=$a:8082,swoole=$a:8086,roadrunner=$a:8087,symfony=$a:8088,go=$a:8083,rust=$a:8084
ENV
)
chown "$OWNER" bench.env

say "Check"
# shellcheck disable=SC1091
. ./bench.env
curl -fsS -m 10 -o /dev/null "$a:8081/up" || fail "the application server does not answer on $a:8081 (security group?)"
./cli/lbench check

cat <<'DONE'

Ready. The full run takes about 3.5 hours; tmux keeps it going when you disconnect:

  tmux new -s bench
  . ./bench.env && ./cli/lbench run --runs 3 --concurrency 64
DONE
