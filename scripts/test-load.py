"""Run isolated, repeatable Krasis input sessions under one-sided load."""
import argparse
import json
import os
from pathlib import Path
import re
import shutil
import statistics
import subprocess
import sys
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]
BASES = {
    "g668": "90e02b30451bcc8223dee8b3db2cfb05bfdb8793",
    "g665": "bce5250c28a4072326ab07268803261d9a947029",
    "g667": "1092cd0b9fb073e1203abcf24585e6847f41e0f7",
}
CASES = ["idle"] + [
    f"{side}-{job}"
    for job in ("build", "memory", "files", "transfer", "mixed")
    for side in ("sender", "receiver")
]


def baseline(tmp, version):
    archive = tmp / (version + ".zip")
    subprocess.run(
        ["git", "archive", "--format=zip", "-o", archive, BASES[version], "go.mod", "go.sum", "internal"],
        check=True, cwd=ROOT,
    )
    root = tmp / version
    with zipfile.ZipFile(archive) as tree:
        tree.extractall(root)
    for name in ("load_work_test.go", "load_session_test.go"):
        path = Path("internal/agent") / name
        shutil.copyfile(ROOT / path, root / path)
    return root


def build(root, tmp):
    source = (root / "internal/localapi/runtime.go").read_text(encoding="utf-8")
    version = "g" + re.search(r"^const AgentGeneration = (\d+)$", source, re.M)[1]
    exe = tmp / (version + ".test.exe")
    subprocess.run(
        ["go", "test", "-c", "-o", exe, "./internal/agent"], cwd=root,
        check=True, env=dict(os.environ, GOWORK="off"),
    )
    return version, exe


def measure(version, exe, case, iteration, seconds):
    env = dict(os.environ, KRASIS_LOAD_CASE=case, KRASIS_LOAD_SECONDS=str(seconds),
               GOMAXPROCS="2", KRASIS_LOAD_CHILD="")
    proc = subprocess.run([exe, "-test.run=^TestLoadLoopback$", "-test.v"],
                          env=env, stdout=subprocess.PIPE, text=True, cwd=exe.parent,
                          timeout=seconds * 2 + 70)
    rows = [line.removeprefix("KRASIS_LOAD ") for line in proc.stdout.splitlines()
            if line.startswith("KRASIS_LOAD ")]
    if proc.returncode or len(rows) != 1:
        raise RuntimeError(f"{version} {case} run {iteration} failed\n{proc.stdout}")
    row = json.loads(rows[0])
    if row["case"] != case or row["seconds"] != seconds:
        raise RuntimeError("scenario mismatch")
    row.update(version=version, run=iteration)
    return row


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--compare", nargs="?", const="g665", choices=BASES,
                        help="also build the pinned baseline (default g665)")
    parser.add_argument("--seconds", type=int, choices=range(1, 61), default=3, metavar="1..60")
    parser.add_argument("--repeat", type=int, choices=range(1, 21), default=2, metavar="1..20")
    parser.add_argument("--case", action="append", choices=CASES + ["receiver-stall", "sender-background", "receiver-background"], dest="cases")
    args = parser.parse_args()
    results = []
    with tempfile.TemporaryDirectory(prefix="krasis-load-") as directory:
        tmp = Path(directory)
        builds = [build(ROOT, tmp)]
        if args.compare:
            builds.append(build(baseline(tmp, args.compare), tmp))
        for case in args.cases or CASES:
            for i in range(1, args.repeat + 1):
                # Alternate order to avoid always measuring the warm run last.
                for version, exe in builds if i % 2 else reversed(builds):
                    row = measure(version, exe, case, i, args.seconds)
                    results.append(row)
                    print(json.dumps(row, sort_keys=True), flush=True)
            for version, _ in builds:
                group = [r for r in results if r["case"] == case and r["version"] == version]
                drops = sum(r["disconnects"] for r in group)
                median = statistics.median(r["p95_us"] for r in group)
                tick = max(r[side + "_tick_p99_us"] for r in group
                           for side in ("sender", "receiver"))
                print(f"{version} {case}: {drops}/{len(group)} interrupted, "
                      f"median input P95 {median:g} us, worst tick P99 {tick} us",
                      file=sys.stderr)
    return int(any(r["disconnects"] for r in results))


if __name__ == "__main__":
    sys.exit(main())
