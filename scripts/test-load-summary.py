"""Check that an interrupted session cannot improve input percentiles."""
from pathlib import Path
from runpy import run_path
import unittest

summarize = run_path(str(Path(__file__).with_name("test-load.py")))["summarize"]


class SummaryTest(unittest.TestCase):
    def test_completed_trials_only(self):
        row = dict(version="g680", case="idle", disconnects=0, missing_moves=0,
                   missing_clicks=0, missing_key_pairs=0, p95_us=10, p99_us=20,
                   interval_p99_us=15, click_p99_us=-1, queue_p99_us=0, recovery_us=None)
        partial = dict(row, disconnects=1, missing_moves=90, p99_us=1)
        result = summarize([row, dict(row, p99_us=30), partial])
        self.assertEqual(result["p99_us"], dict(n=2, median=25, low=20, high=30))
        self.assertEqual(result["queue_p99_us"]["median"], 0)
        self.assertEqual(result["missing_moves"], 90)
        self.assertEqual(result["disconnects"], 1)
        self.assertIsNone(result["recovery_us"])
        self.assertIsNone(result["click_p99_us"])
        self.assertIsNone(summarize([partial])["p99_us"])


if __name__ == "__main__":
    unittest.main()
