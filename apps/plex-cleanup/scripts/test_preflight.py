import copy
import json
import unittest
from pathlib import Path
from preflight import inspect_topology


class PreflightTests(unittest.TestCase):
    def setUp(self):
        self.data = json.loads((Path(__file__).resolve().parent.parent / "deploy/topology.example.json").read_text())

    def test_example_requires_review(self):
        self.assertTrue(any(not passed for _, passed in inspect_topology(self.data)))

    def test_verified_manifest_and_unsafe_changes(self):
        for dependency in self.data["dependencies"].values():
            dependency["verified"] = True
        self.data["state"] = {"durable_local_storage_verified": True, "backup_verified": True}
        self.assertTrue(all(passed for _, passed in inspect_topology(self.data)))
        unsafe = copy.deepcopy(self.data)
        unsafe["application"]["published_ports"] = ["8788"]
        self.assertFalse(all(passed for _, passed in inspect_topology(unsafe)))

    def test_extra_fields_are_rejected(self):
        self.data["unexpected"] = "value"
        with self.assertRaises(ValueError):
            inspect_topology(self.data)


if __name__ == "__main__":
    unittest.main()
