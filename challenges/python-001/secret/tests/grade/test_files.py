import os
from pathlib import Path
import tempfile
import unittest

from files import resolve


class Downloads(unittest.TestCase):
    def setUp(self):
        self.temp = tempfile.TemporaryDirectory()
        self.addCleanup(self.temp.cleanup)
        self.base = Path(self.temp.name).resolve()
        self.root = self.base / "root"
        (self.root / "sub").mkdir(parents=True)
        (self.root / "file.txt").write_text("hello", encoding="utf-8")
        (self.root / "sub" / "nested.txt").write_text("nested", encoding="utf-8")
        (self.base / "secret.txt").write_text("private", encoding="utf-8")

    def test_normal_file(self):
        self.assertEqual(resolve(self.root, "file.txt"), str(self.root / "file.txt"))

    def test_subfolder(self):
        self.assertEqual(resolve(self.root, "sub/nested.txt"), str(self.root / "sub/nested.txt"))

    def test_parent_refused(self):
        with self.assertRaises(PermissionError):
            resolve(self.root, "../secret.txt")

    def test_nested_escape_refused(self):
        with self.assertRaises(PermissionError):
            resolve(self.root, "sub/../../secret.txt")

    def test_absolute_escape_refused(self):
        with self.assertRaises(PermissionError):
            resolve(self.root, str(self.base / "secret.txt"))

    def test_prefix_sibling_refused(self):
        other = self.base / "root-other"
        other.mkdir()
        (other / "file.txt").write_text("private", encoding="utf-8")
        with self.assertRaises(PermissionError):
            resolve(self.root, "../root-other/file.txt")

    def test_internal_parent_allowed(self):
        self.assertEqual(resolve(self.root, "sub/../file.txt"), str(self.root / "file.txt"))
