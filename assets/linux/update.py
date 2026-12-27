"""Krasis-only APT worker. No package, path or command comes from the desktop."""
import os
import re
import socket
import struct
import subprocess
import time

# BEGIN generated preview policy
PREVIEW_MAX = 1000000
PREVIEW_MIN = {
    "0.9.4": 1,
    "1.0.0": 679,
    "1.1.0": 679,
    "1.2.0": 679,
    "1.3.0": 679,
    "1.4.0": 679,
    "2.0.0": 679,
    "2.1.0": 679,
    "2.2.0": 679,
    "2.3.0": 679,
    "2.4.0": 679,
    "2.5.0": 679,
    "2.6.0": 679,
    "2.7.0": 679,
    "2.8.0": 679,
    "2.9.0": 679,
    "0.10.0": 680,
    "0.11.0": 680,
    "0.12.0": 680,
    "0.13.0": 680,
    "0.14.0": 680,
    "0.15.0": 680,
    "0.16.0": 680,
}
# END generated preview policy

PACKAGE = "krasis-workspace"
CONFIG = "/usr/lib/krasis/update.conf"
SOCKET = "/run/krasis-update/idle"


def output(*args):
    return subprocess.check_output(args, text=True, timeout=30).strip()


def active_uid():
    session = output("loginctl", "show-seat", "seat0", "-p", "ActiveSession", "--value")
    if not session.isalnum():
        return None
    uid = output("loginctl", "show-session", session, "-p", "User", "--value")
    return int(uid) if uid.isdecimal() else None


def wait_idle(seconds):
    # The socket is only an idle hint. It cannot grant package privileges.
    owner = active_uid()
    if owner is None:
        return False
    end = time.monotonic() + seconds
    with socket.socket(socket.AF_UNIX) as listener:
        listener.bind(SOCKET)
        listener.listen(1)
        os.chown(SOCKET, owner, -1)
        os.chmod(SOCKET, 0o600)
        try:
            while time.monotonic() < end:
                listener.settimeout(max(0.01, end - time.monotonic()))
                try:
                    client, _ = listener.accept()
                except TimeoutError:
                    return False
                with client:
                    _, uid, _ = struct.unpack("iII", client.getsockopt(
                        socket.SOL_SOCKET, socket.SO_PEERCRED, 12))
                    if uid == owner == active_uid():
                        return True
            return False
        finally:
            os.unlink(SOCKET)


def plan():
    simulation = output("apt-get", "-c", CONFIG, "-s", "--only-upgrade",
                        "--no-install-recommends", "--no-remove", "install", PACKAGE)
    actions = [s for s in simulation.splitlines() if s.startswith(("Inst ", "Conf ", "Remv ", "Purg "))]
    if not actions:
        return None
    if len(actions) != 2:
        raise ValueError("Unexpected APT changes")
    match = re.fullmatch(r"Inst krasis-workspace \[([^ ]+)\] \(([0-9]+\.[0-9]+\.[0-9]+~preview\.g[1-9][0-9]{0,9}-[1-9][0-9]?) KrasisUbuntuPreview:ubuntu-preview \[amd64\]\)", actions[0])
    if not match or actions[1] != "Conf krasis-workspace (" + actions[0].split(" (", 1)[1]:
        raise ValueError("Unexpected package, origin or version")
    old, new = match.groups()
    base, suffix = new.split("~preview.g")
    generation = int(suffix.split("-")[0])
    previous = re.fullmatch(r"([0-9]+[.][0-9]+[.][0-9]+)~preview[.]g([0-9]+)-[0-9]+", old)
    if not previous or generation < int(previous[2]) or (base != previous[1] and generation == int(previous[2])):
        raise ValueError("Preview generation did not advance")
    if base not in PREVIEW_MIN or not PREVIEW_MIN[base] <= generation <= PREVIEW_MAX:
        raise ValueError("Unsupported preview version or generation")
    subprocess.run(["dpkg", "--compare-versions", new, "gt", old], check=True)
    return PACKAGE + "=" + new


def main():
    policy = output("apt-config", "shell", "enabled", "APT::Periodic::Enable",
                    "upgrade", "APT::Periodic::Unattended-Upgrade")
    if "='0'" in policy or active_uid() is None:
        return
    os.makedirs("/var/cache/krasis-update/lists/partial", exist_ok=True)
    apt = ["apt-get", "-c", CONFIG, "-q"]
    subprocess.run(apt + ["update"], check=True, timeout=120)
    target = plan()
    if not target:
        return
    install = apt + ["-y", "--only-upgrade", "--no-remove", "--no-install-recommends", "install", target]
    subprocess.run(install + ["--download-only"], check=True, timeout=180)
    if wait_idle(780) and plan() == target and wait_idle(12):
        subprocess.run(install + ["--no-download"], check=True)
        # Correlate only this successful idle installation with the installed
        # executable. This receipt has no role in authorizing future installs.
        try:
            image = os.stat("/usr/lib/krasis/krasis")
            receipt = "/var/cache/krasis-update/last-idle"
            with open(receipt + ".tmp", "w", encoding="ascii") as stream:
                stream.write(f"{target} {image.st_dev} {image.st_ino} {image.st_ctime_ns}\n")
            os.replace(receipt + ".tmp", receipt)
        except OSError:
            print("Krasis idle installation receipt unavailable")


if __name__ == "__main__":
    main()
