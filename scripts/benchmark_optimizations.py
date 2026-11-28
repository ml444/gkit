#!/usr/bin/env python3
"""Reproducible, in-process optimization benchmarks; no external services."""
import json
import os
import platform as host_platform
from pathlib import Path
import re
import statistics
import sys
import subprocess

root = Path(__file__).resolve().parents[1]
results = root / "docs/optimization/results/2026-11-19"
results.mkdir(parents=True, exist_ok=True)
env = dict(os.environ, GOMAXPROCS="4")
version = subprocess.check_output(["go", "version"], cwd=root, text=True).strip()
platform = subprocess.check_output(["uname", "-sm"], text=True).strip()
try:
    cpu = subprocess.check_output(["sysctl", "-n", "machdep.cpu.brand_string"], text=True, stderr=subprocess.DEVNULL).strip()
except (OSError, subprocess.CalledProcessError):
    cpu = host_platform.processor() or host_platform.machine()
(results / "environment.json").write_text(json.dumps({"go":version,"platform":platform,"cpu":cpu,"gomaxprocs":4,"count":5,"benchtime":"200ms","date":"2026-11-19"}, indent=2)+"\n")
common = ["-mod=readonly", "-run=^$", "-benchmem", "-benchtime=200ms", "-count=5"]
commands = [
    ("core", ["go","test",*common,"-bench=Benchmark(Reservation|RuleMatching|LRUConcurrentHit|DiscoveryCacheHit|GzipResponse)$","./middleware/idempotency","./middleware/ratelimit","./pkg/containerx/lru","./discovery","./middleware/gzip"]),
    ("routes", ["go","test",*common,"-bench=BenchmarkRouteExperiment$","./transport/httpx"]),
    ("sqlx", ["go","-C","dbx/sqlx","test",*common,"-bench=BenchmarkSQLxBatch$"]),
    ("concurrency", ["go","test",*common,"-bench=Benchmark(CircuitBreakerConcurrent|GzipConcurrent)$","./middleware/circuitbreaker","./middleware/gzip"]),
    ("metrics", ["go","-C","middleware/metrics","test",*common,"-bench=BenchmarkMetrics(Request|Concurrent)$"]),
]
rows = {}
for label, command in commands:
    if sys.argv[1:] and label not in sys.argv[1:]:
        continue
    print(f"Running {label} benchmarks...", flush=True)
    with (results / (label+".txt")).open("w") as log:
        subprocess.run(command, cwd=root, env=env, stdout=log, stderr=subprocess.STDOUT, check=True)
for label, _ in commands:
    if not (results / (label+".txt")).exists():
        continue
    for line in (results / (label+".txt")).read_text().splitlines():
        fields = line.split()
        if len(fields)<4 or not fields[0].startswith("Benchmark") or not fields[1].isdigit():
            continue
        name = re.sub(r"-\d+$", "", fields[0])
        metrics = rows.setdefault(name, {})
        for value, unit in zip(fields[2::2], fields[3::2]):
            metrics.setdefault(unit, []).append(float(value))
lines = ["# Benchmark results", "", f"{version}; {platform}; {cpu}; GOMAXPROCS=4; 5 repetitions × 200ms. In-process benchmarks; no TCP/TLS or external databases.", "", "| Benchmark | ns/op median [min, max] | B/op | allocs/op | SQL/op |", "|---|---:|---:|---:|---:|"]
for name, metrics in sorted(rows.items()):
    samples = metrics["ns/op"]
    values = [f"{statistics.median(samples):.2f} [{min(samples):.2f}, {max(samples):.2f}]"]
    for unit in ["B/op", "allocs/op", "sql/op"]:
        values.append(f"{statistics.median(metrics[unit]):g}" if unit in metrics else "—")
    lines.append("| "+name+" | "+" | ".join(values)+" |")
(results / "summary.md").write_text("\n".join(lines)+"\n")
(results / "samples.json").write_text(json.dumps(rows, indent=2)+"\n")
print(f"Saved {len(rows)} benchmark groups to {results}", flush=True)
