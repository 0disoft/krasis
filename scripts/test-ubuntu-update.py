import json
import os
from pathlib import Path
import socket
import sys
import tempfile
import threading
import time
import unittest
from unittest.mock import patch

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "assets/linux"))
import update

TARGET = "krasis-workspace=0.9.4~preview.g630-1"
VERSION = "(0.9.4~preview.g630-1 KrasisUbuntuPreview:ubuntu-preview [amd64])"
PLAN = f"Inst krasis-workspace [0.9.4~preview.g629-1] {VERSION}\nConf krasis-workspace {VERSION}"


class UpdateTest(unittest.TestCase):
    def test_shared_policy(self):
        cases = json.loads(Path(__file__).with_name("preview-cases.json").read_text())
        for version, generation in cases.items():
            plan = PLAN.replace("0.9.4~preview.g630-1", version)
            with self.subTest(version=version), patch.object(update, "output", return_value=plan):
                if generation:
                    self.assertEqual(update.plan(), "krasis-workspace=" + version)
                else:
                    with self.assertRaises(ValueError):
                        update.plan()

    def test_major_bridge(self):
        for base in ("1.0.0", "1.0.1", "1.0.0-rc", "2.0.0", "2.0.1", "2.10.0", "2.0.0-rc", "3.0.0"):
            with patch.object(update, "output", return_value=PLAN.replace("0.9.4~preview.g630", base + "~preview.g701")):
                if base in ("1.0.0", "2.0.0"):
                    self.assertEqual(update.plan(), TARGET.replace("0.9.4~preview.g630", base + "~preview.g701"))
                else:
                    with self.assertRaises(ValueError):
                        update.plan()

    def test_roadmap_packages(self):
        for minor in range(5):
            version = f"1.{minor}.0~preview.g701-1"
            with patch.object(update, "output", return_value=PLAN.replace("0.9.4~preview.g630-1", version)):
                self.assertEqual(update.plan(), "krasis-workspace=" + version)
        for minor in range(10):
            version = f"2.{minor}.0~preview.g701-1"
            with patch.object(update, "output", return_value=PLAN.replace("0.9.4~preview.g630-1", version)):
                self.assertEqual(update.plan(), "krasis-workspace=" + version)
        with patch.object(update, "output", return_value=PLAN.replace("0.9.4~preview.g630", "2.0.0~preview.g678")), self.assertRaises(ValueError):
            update.plan()
        for version in ("2.9.0~preview.g700-1", "1.5.0~preview.g701-1", "1.4.0~preview.g678-1", "1.4.0~preview.g699-1", "1.4.0~preview.g700-1"):
            candidate = PLAN.replace("g629", "g700").replace("0.9.4~preview.g630-1", version)
            with patch.object(update, "output", return_value=candidate), self.assertRaises(ValueError):
                update.plan()
        with patch.object(update, "output", return_value=PLAN.replace("g630-1", "g629-2")):
            self.assertEqual(update.plan(), TARGET.replace("g630-1", "g629-2"))

    def test_simulation(self):
        with patch.object(update, "output", return_value=PLAN):
            self.assertEqual(update.plan(), TARGET)
        for bad in (PLAN + "\nRemv other", PLAN + "\nInst other",
                    PLAN.replace("KrasisUbuntuPreview", "Other"),
                    PLAN.replace("amd64", "arm64"), PLAN.splitlines()[0]):
            with patch.object(update, "output", return_value=bad):
                with self.assertRaises(ValueError):
                    update.plan()

    def test_idle_socket(self):
        with tempfile.TemporaryDirectory() as temp, \
             patch.object(update, "SOCKET", temp + "/idle"), \
             patch.object(update, "active_uid", return_value=os.getuid()):
            self.assertFalse(update.wait_idle(0.02))
            def connect():
                deadline = time.monotonic() + 2
                while time.monotonic() < deadline:
                    with socket.socket(socket.AF_UNIX) as client:
                        try:
                            client.connect(update.SOCKET)
                            return
                        except (FileNotFoundError, ConnectionRefusedError):
                            time.sleep(0.01)
            thread = threading.Thread(target=connect)
            thread.start()
            self.assertTrue(update.wait_idle(2))
            thread.join()
            self.assertFalse(os.path.exists(update.SOCKET))

    def test_apply_only_after_idle_and_unchanged_plan(self):
        for idle, second, expected in (([False], TARGET, False),
                                       ([True], None, False),
                                       ([True, False], TARGET, False),
                                       ([True, True], TARGET, True)):
            with patch.object(update, "active_uid", return_value=1000), \
                 patch.object(update, "output", return_value="upgrade='1'"), \
                 patch.object(update.os, "makedirs"), \
                 patch.object(update, "plan", side_effect=[TARGET, second]), \
                 patch.object(update, "wait_idle", side_effect=idle), \
                 patch.object(update.subprocess, "run") as run:
                update.main()
                commands = [call.args[0] for call in run.call_args_list]
                self.assertIn("--download-only", commands[1])
                self.assertEqual(len(commands), 3 if expected else 2)
                if expected:
                    self.assertIn("--no-download", commands[-1])
                    self.assertIn(TARGET, commands[-1])


if __name__ == "__main__":
    unittest.main()
