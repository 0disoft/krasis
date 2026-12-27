"""Run isolated, repeatable Krasis input sessions under one-sided load."""
import argparse
from contextlib import contextmanager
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
    "g680": "a42da60a91c3da19c7eba28db9c5af9ce94cefe1",
    "g678": "e9c36ee79571dda5fe462d1f772bfd575bc8542d",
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


def build(root, tmp, label="current"):
    source = (root / "internal/localapi/runtime.go").read_text(encoding="utf-8")
    version = "g" + re.search(r"^const AgentGeneration = (\d+)$", source, re.M)[1]
    exe = tmp / (label + ".test.exe")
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


def cpu_sample():
    """Host-wide (busy, total) counters. Windows kernel time includes idle."""
    if sys.platform == "win32":
        import ctypes
        idle, kernel, user = (ctypes.c_uint64() for _ in range(3))
        if not ctypes.windll.kernel32.GetSystemTimes(
                ctypes.byref(idle), ctypes.byref(kernel), ctypes.byref(user)):
            raise ctypes.WinError()
        total = kernel.value + user.value
        return total - idle.value, total
    with open("/proc/stat", encoding="ascii") as stat:
        ticks = list(map(int, stat.readline().split()[1:9]))
    return sum(ticks) - ticks[3] - ticks[4], sum(ticks)


@contextmanager
def saturate(exe):
    # Keep the load below interactive priority and bound orphan lifetime.
    opts = ({"creationflags": subprocess.BELOW_NORMAL_PRIORITY_CLASS}
            if sys.platform == "win32" else {"preexec_fn": lambda: os.nice(10)})
    with subprocess.Popen([exe, "-test.run=^TestLoadHostCPU$", "-test.timeout=120s"],
                          cwd=exe.parent, env=dict(os.environ, KRASIS_LOAD_HOST="1"),
                          stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True, **opts) as proc:
        try:
            if proc.stdout.readline().strip() != "LOAD_READY":
                raise RuntimeError("CPU worker did not start")
            yield
        finally:
            proc.stdin.close()
            try:
                proc.wait(timeout=10)
            except subprocess.TimeoutExpired:
                proc.kill()
                proc.wait()
                raise
        if proc.returncode:
            raise RuntimeError("CPU worker failed")


def verify_trial(row):
    seconds = row["seconds"]
    if (row["disconnects"] or row["sent"] != seconds * 500 + 1 or
            row["delivered"] != row["sent"] or row["key_pairs"] != seconds * 20):
        raise RuntimeError("interruption or incomplete input")
    for side in ("sender", "receiver"):
        if min(row[side + key] for key in ("_ticks", "_heartbeats", "_received")) <= 0:
            raise RuntimeError("missing heartbeat evidence")
        if row[side + "_tick_p99_us"] > 100_000:
            raise RuntimeError("heartbeat P99 above 100 ms")
    if row["case"] == "receiver-stall":
        return  # Includes a deliberate 1.35 s input pause.
    cycles = row[row["case"].split("-")[0] + "_cycles"]
    if any(cycles.get(job, 0) <= 0 for job in ("memory", "files", "transfer")):
        raise RuntimeError("incomplete combined workload")
    if row["cpu_percent"] < 95:
        raise RuntimeError("host CPU load below 95%")
    if row["p95_us"] > 30_000:
        raise RuntimeError("input P95 above 30 ms")


def reconnect_under_load(version, exe):
    # The helper announces readiness after binding. Measure until the new
    # authenticated session starts, excluding the simulated outage.
    with saturate(exe):
        busy, total = cpu_sample()
        proc = subprocess.run(
            [exe, "-test.run=^TestRecoveryTargetProcessRestart$", "-test.v",
             "-test.count=20", "-test.timeout=100s"],
            stdout=subprocess.PIPE, text=True, cwd=exe.parent, timeout=110)
        end_busy, end_total = cpu_sample()
    samples = sorted(map(int, re.findall(r"ACTIVE=.*? elapsed_us=(\d+)", proc.stdout)))
    if proc.returncode or len(samples) != 20:
        raise RuntimeError(f"missing restart evidence\n{proc.stdout}")
    row = {"version": version, "case": "peer-restart", "samples": len(samples),
           "cpu_percent": 100 * (end_busy - busy) / (end_total - total),
           "p95_us": samples[18], "max_us": samples[-1]}
    print(json.dumps(row, sort_keys=True), flush=True)
    if row["cpu_percent"] < 95 or row["p95_us"] > 2_000_000:
        raise RuntimeError("restart missed CPU or recovery budget")


def stability(version, exe):
    for case in ("sender-combined", "receiver-combined", "receiver-stall"):
        for iteration in range(1, 4):
            if case == "receiver-stall":
                row = measure(version, exe, case, iteration, 3)
            else:
                with saturate(exe):
                    busy, total = cpu_sample()
                    row = measure(version, exe, case, iteration, 5)
                    end_busy, end_total = cpu_sample()
                row["cpu_percent"] = 100 * (end_busy - busy) / (end_total - total)
            print(json.dumps(row, sort_keys=True), flush=True)
            verify_trial(row)
    reconnect_under_load(version, exe)
    return 0


def summarize(group):
    complete = [r for r in group if not r["disconnects"]]
    summary = {"version": group[0]["version"], "case": group[0]["case"],
               "runs": len(group), "disconnects": len(group) - len(complete)}
    for key in ("missing_moves", "missing_clicks", "missing_key_pairs"):
        summary[key] = sum(r[key] for r in group)
    # An interrupted trial often has a deceptively fast prefix.
    for key in ("p95_us", "p99_us", "interval_p99_us", "click_p99_us", "queue_p99_us", "recovery_us"):
        values = [r[key] for r in complete if r[key] is not None and r[key] >= 0]
        summary[key] = (dict(n=len(values), median=statistics.median(values),
                             low=min(values), high=max(values)) if values else None)
    return summary


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--compare", nargs="?", const="g665", choices=BASES,
                        help="also build the pinned baseline (default g665)")
    parser.add_argument("--seconds", type=int, choices=range(1, 61), default=3, metavar="1..60")
    parser.add_argument("--repeat", type=int, choices=range(1, 21), default=2, metavar="1..20")
    parser.add_argument("--case", action="append", choices=CASES + [
        "receiver-paced", "receiver-stepped", "sender-mixed-no-transfer", "receiver-mixed-no-transfer",
        "receiver-stall", "receiver-stall-clicks", "sender-background", "receiver-background",
    ], dest="cases")
    parser.add_argument("--pacing-trial", action="store_true",
                        help="alternate mixed load without transfer, with fixed and with stepped pacing")
    parser.add_argument("--stability", action="store_true",
                        help="run fixed CPU saturation and fault regression gates")
    parser.add_argument("--minor", action="store_true", help="paired g678 release matrix, at least five trials")
    args = parser.parse_args()
    if args.pacing_trial and (args.minor or args.compare or args.cases or args.seconds < 2):
        parser.error("--pacing-trial fixes workloads on one build and requires at least 2 seconds")
    if args.minor:
        if args.cases or args.compare or args.seconds < 2:
            parser.error("--minor requires at least 2 seconds and fixes the baseline and cases")
        args.compare = "g678"
        args.repeat = max(args.repeat, 5)
        args.cases = ["idle", "receiver-stall", "receiver-stall-clicks"] + [
            f"{side}-{job}" for job in ("build", "transfer", "mixed")
            for side in ("sender", "receiver")
        ]
    if args.stability and len(sys.argv) != 2:
        parser.error("--stability uses a fixed matrix and cannot be combined with other flags")
    results = []
    with tempfile.TemporaryDirectory(prefix="krasis-load-") as directory:
        tmp = Path(directory)
        builds = [build(ROOT, tmp)]
        if args.pacing_trial:
            cases = ["receiver-mixed-no-transfer", "receiver-paced", "receiver-stepped"]
            for i in range(max(args.repeat, 5)):
                offset = i % len(cases)
                for case in cases[offset:] + cases[:offset]:
                    row = measure(*builds[0], case, i + 1, args.seconds)
                    results.append(row)
                    print(json.dumps(row, sort_keys=True), flush=True)
            for case in cases:
                summary = summarize([r for r in results if r["case"] == case])
                print(json.dumps(summary, sort_keys=True), file=sys.stderr)
            return int(any(r["disconnects"] for r in results))
        if args.stability:
            return stability(*builds[0])
        if args.compare:
            builds.append(build(baseline(tmp, args.compare), tmp, args.compare))
        if len(builds) == 2 and builds[0][0] == builds[1][0]:
            builds[0] = (builds[0][0] + "-working", builds[0][1])
        for case in dict.fromkeys(args.cases or CASES):
            for i in range(1, args.repeat + 1):
                # Alternate order to avoid always measuring the warm run last.
                for version, exe in builds if i % 2 else reversed(builds):
                    row = measure(version, exe, case, i, args.seconds)
                    results.append(row)
                    print(json.dumps(row, sort_keys=True), flush=True)
            for version, _ in builds:
                group = [r for r in results if r["case"] == case and r["version"] == version]
                summary = summarize(group)
                drops = summary["disconnects"]
                print(json.dumps(summary, sort_keys=True), file=sys.stderr)
                if not summary["p95_us"]:
                    print(f"{version} {case}: {drops}/{len(group)} interrupted, no complete sample",
                          file=sys.stderr)
                    continue
                median = summary["p95_us"]["median"]
                tick = max(r[side + "_tick_p99_us"] for r in group
                           for side in ("sender", "receiver"))
                print(f"{version} {case}: {drops}/{len(group)} interrupted, "
                      f"median input P95 {median:g} us, worst tick P99 {tick} us",
                      file=sys.stderr)
    return int(any(r["disconnects"] for r in results))


if __name__ == "__main__":
    sys.exit(main())
