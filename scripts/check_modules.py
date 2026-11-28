#!/usr/bin/env python3
"""Run every Go module without modifying manifests; retain per-module JSON logs."""
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile

root = Path(__file__).resolve().parents[1]
inventory = subprocess.check_output(["git", "ls-files", "--cached", "--others", "--exclude-standard"], cwd=root, text=True)
modules = sorted({str(Path(p).parent) for p in inventory.splitlines() if Path(p).name == "go.mod"})
results = Path(os.environ.get("GKIT_TEST_RESULTS") or tempfile.mkdtemp(prefix="gkit-module-tests-"))
results.mkdir(parents=True, exist_ok=True)
args = sys.argv[1:]
vet = bool(args and args[0] == "--vet")
if vet:
    args = args[1:]
failed = []
print(f"Testing {len(modules)} modules; logs: {results}", flush=True)
for module in modules:
    command = ["go", "vet", "-mod=readonly", *args, "./..."] if vet else ["go", "test", "-mod=readonly", "-json", *args, "./..."]
    run = subprocess.run(command, cwd=root / module, text=True, stdout=subprocess.PIPE, stderr=subprocess.STDOUT)
    log = results / ((module.replace("/", "__") if module != "." else "root") + ".jsonl")
    log.write_text(run.stdout)
    categories = {"VET"} if vet and run.returncode else set()
    if run.returncode:
        for line in run.stdout.splitlines():
            try:
                event = json.loads(line)
            except ValueError:
                event = {"Output": line}
            output = event.get("Output", "")
            if event.get("Action") == "fail" and event.get("Test"):
                categories.add("TEST")
            if event.get("FailedBuild") or event.get("Action") == "build-fail" or "[build failed]" in output or "[setup failed]" in output:
                categories.add("BUILD")
            if any(s in output.lower() for s in ("operation not permitted", "permission denied", "module lookup disabled", "cannot connect to the docker", "updates to go.mod needed")):
                categories.add("ENVIRONMENT")
        failed.append(module)
    state = "PASS" if run.returncode == 0 else "+".join(sorted(categories or {"COMMAND"}))
    print(f"{state:24} {module} ({log.name})", flush=True)
print(f"{len(modules)-len(failed)}/{len(modules)} modules passed; logs: {results}")
sys.exit(bool(failed))
