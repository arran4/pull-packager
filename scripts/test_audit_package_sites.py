import json
from pathlib import Path
import tempfile
import unittest
from audit_package_sites import expected, catalogue_pairs, local_url, Links

class AuditTest(unittest.TestCase):
    def test_project_prefix(self):
        base = "https://owner.github.io/repo/"
        self.assertEqual(local_url(base, base+"packages/a/1/", "../../"), base+"packages/")
        self.assertEqual(local_url(base, base+"packages/a/1/", "../../../"), base)
        self.assertIsNone(local_url(base, base, "https://owner.github.io/other/"))
        with self.assertRaises(ValueError):
            local_url(base, base+"packages/a/1/", "../../../../")
    def test_inventory_comparison(self):
        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            (root/"bucket").mkdir()
            (root/"bucket/demo.json").write_text(json.dumps({"version":"1.2"}))
            self.assertEqual(expected("scoop-bucket", root), {("demo","1.2")})
        self.assertEqual(catalogue_pairs("scoop-bucket", [{"Name":"demo","Version":"1.2"}]), {("demo","1.2")})
        self.assertEqual(catalogue_pairs("winget-pkgs", {"packages":[{"id":"a.b","versions":["1","2"]}]}), {("a.b","1"),("a.b","2")})
    def test_links(self):
        parser = Links()
        parser.feed('<a href="../">Back</a><script src="search.js"></script>')
        self.assertEqual(parser.links, ["../", "search.js"])
