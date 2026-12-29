import json
from pathlib import Path
from tempfile import TemporaryDirectory
import unittest

from verify import verify


class AdapterTest(unittest.TestCase):
    def setUp(self):
        tmp = TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.folder = Path(tmp.name)
        self.version = "e" * 40
        self.request = dict(action="test.verify@1", provider="local-results@1",
                            operation="test-1", connection="local", project="photo",
                            args=dict(version=self.version, reference="A/1", run_id="job-1"))
        self.record = dict(connection="local", project="photo", version=self.version,
                           reference="A/1", run_id="job-1", operation="test-1",
                           status="pass", evidence="suite A, 45/45")
        self.path = self.folder / (self.version + ".test-1.json")

    def test_pending_and_result(self):
        self.assertEqual(verify(self.request, self.folder)["status"], "pending")
        for status in ("pass", "rework", "blocked", "pending"):
            self.path.write_text(json.dumps(dict(self.record, status=status)))
            self.assertEqual(verify(self.request, self.folder),
                             dict(operation="test-1", version=self.version,
                                  status=status, evidence=self.record["evidence"]))

    def test_unrelated_or_ambiguous(self):
        for change in (dict(version="b" * 40), dict(connection="other"), dict(project="other"),
                       dict(operation="old"), dict(run_id="old"),
                       dict(reference="other"), dict(evidence=" "), dict(status="unknown")):
            self.path.write_text(json.dumps(dict(self.record, **change)))
            self.assertEqual(verify(self.request, self.folder)["status"], "blocked")
        self.path.write_text('{"status":"pass","status":"blocked"}')
        with self.assertRaises(ValueError):
            verify(self.request, self.folder)
        with self.assertRaises(ValueError):
            verify(dict(self.request, operation="../other"), self.folder)
        self.request["args"]["version"] = "../not-a-commit"
        with self.assertRaises(ValueError):
            verify(self.request, self.folder)


if __name__ == "__main__":
    unittest.main()
