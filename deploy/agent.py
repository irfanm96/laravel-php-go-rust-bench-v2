#!/usr/bin/env python3
"""Runs on the application server, as root: answers what each application uses, and runs them one at a time.

  agent.py --listen 10.0.0.10:9300 --unit php=bench-php.service --unit go=bench-go.service

  GET  /              memory and CPU of every running application, and the CPU of the whole server
  POST /only?app=go   stop the other applications and start this one
  POST /all           start them all

Every request needs the header X-Bench-Token with the value of BENCH_TOKEN. The numbers come from each systemd unit's
control group, so every process of an application counts, and shared memory counts once. Python, because Ubuntu has it:
nothing to build on the application server.
"""
import argparse
import hmac
import http.server
import json
import os
import subprocess
import threading
import urllib.parse

CGROUPS = "/sys/fs/cgroup/system.slice"
switching = threading.Lock()


def keys(path):
    with open(path) as f:
        return {name: int(value) for name, value in (line.split() for line in f)}


def usage(units, cgroups=CGROUPS, stat="/proc/stat"):
    # cpu user nice system idle iowait irq softirq steal (guest time is already part of user)
    with open(stat) as f:
        ticks = [int(n) for n in f.readline().split()[1:9]]
    out = {"apps": {}, "cpu_total": sum(ticks), "cpu_busy": sum(ticks) - ticks[3] - ticks[4]}
    for name, unit in units.items():
        try:
            memory = keys(os.path.join(cgroups, unit, "memory.stat"))
            cpu = keys(os.path.join(cgroups, unit, "cpu.stat"))
        except FileNotFoundError:
            continue  # not running
        # Without the file cache, which the kernel gives back when memory is needed.
        out["apps"][name] = {"memory_bytes": memory["anon"] + memory["shmem"], "cpu_usec": cpu["usage_usec"]}
    return out


def systemctl(*args):
    done = subprocess.run(["systemctl", *args], capture_output=True, text=True)
    if done.returncode != 0:
        raise RuntimeError("systemctl %s: %s" % (" ".join(args), done.stderr.strip()))


def switch(units, wanted):
    """Leaves exactly the wanted applications running."""
    with switching:
        others = [unit for name, unit in units.items() if name not in wanted]
        if others:
            systemctl("stop", *others)
        for name in wanted:
            # systemd refuses a unit that starts too often; these starts are on purpose.
            subprocess.run(["systemctl", "reset-failed", units[name]], capture_output=True)
            systemctl("start", units[name])


def handler(units, token):
    class Handler(http.server.BaseHTTPRequestHandler):
        protocol_version = "HTTP/1.1"
        timeout = 60

        def answer(self, status, body):
            raw = json.dumps(body).encode()
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(raw)))
            self.end_headers()
            self.wfile.write(raw)

        def handle_request(self, act):
            if not hmac.compare_digest(self.headers.get("X-Bench-Token", "").encode(), token.encode()):
                return self.answer(404, {"message": "not found"})
            try:
                self.answer(*act(urllib.parse.urlsplit(self.path)))
            except (OSError, RuntimeError) as e:
                self.answer(500, {"message": str(e)})

        def do_GET(self):
            self.handle_request(lambda url: (200, usage(units)))

        def do_POST(self):
            def act(url):
                app = urllib.parse.parse_qs(url.query).get("app", [""])[0]
                if url.path == "/all":
                    switch(units, list(units))
                elif url.path == "/only" and app in units:
                    switch(units, [app])
                else:
                    return 404, {"message": "unknown application or action"}
                return 200, {"ok": True}
            self.handle_request(act)

        def log_message(self, *args):
            pass

    return Handler


def main():
    p = argparse.ArgumentParser()
    p.add_argument("--listen", default="127.0.0.1:9300")
    p.add_argument("--unit", action="append", required=True, metavar="NAME=UNIT")
    args = p.parse_args()
    token = os.environ.get("BENCH_TOKEN", "")
    if not token:
        raise SystemExit("agent: BENCH_TOKEN is not set")
    host, port = args.listen.rsplit(":", 1)
    units = dict(u.split("=", 1) for u in args.unit)
    http.server.ThreadingHTTPServer((host, int(port)), handler(units, token)).serve_forever()


if __name__ == "__main__":
    main()
