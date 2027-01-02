import subprocess
import sys
import tarfile
import tempfile
import unittest
from pathlib import Path


class TowerPackageTests(unittest.TestCase):
    def test_untracked_copies_do_not_change_release(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory) / "app"
            (root / "scripts").mkdir(parents=True)
            (root / "src").mkdir()
            script = root / "scripts/package-tower.py"
            script.write_bytes(Path(__file__).with_name(script.name).read_bytes())
            subprocess.run(["git", "init", "-q"], cwd=directory, check=True)
            for name in (
                "Dockerfile .dockerignore go.mod package.json package-lock.json "
                "index.html tsconfig.json vite.config.ts insights.go "
                "removal_executor.go src/library.ts src/main.tsx"
            ).split():
                (root / name).write_text(name)
            subprocess.run(["git", "add", "."], cwd=root, check=True)
            archive = root / "package.tar.gz"

            def package():
                return subprocess.check_output([sys.executable, script, archive])

            before = package()
            for name in ("insights 2.go", "src/main 2.tsx", "secret.go"):
                (root / name).write_text("untracked")
            self.assertEqual(before, package())
            with tarfile.open(archive) as contents:
                self.assertEqual(len(contents.getnames()), 12)
            (root / "insights.go").write_text("updated")
            self.assertNotEqual(before, package())
            (root / "insights.go").unlink()
            with self.assertRaises(subprocess.CalledProcessError):
                subprocess.check_output([sys.executable, script, archive], stderr=subprocess.PIPE)
