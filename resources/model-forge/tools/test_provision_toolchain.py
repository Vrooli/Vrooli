import subprocess
import sys
import tempfile
import unittest
from pathlib import Path

import provision_toolchain


class ProvisionToolchainWrapperTest(unittest.TestCase):
    def test_wrapper_checks_source_and_forwards_arguments_to_venv_python(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            bin_dir = root / "venv" / "bin"
            bin_dir.mkdir(parents=True)
            (bin_dir / "python").symlink_to(sys.executable)
            script = root / "engine.py"
            script.write_text("import sys; print('engine:', *sys.argv[1:])\n", encoding="utf-8")
            wrapper = bin_dir / "engine"

            provision_toolchain.write_wrapper(bin_dir.parent, "engine", script)
            result = subprocess.run([str(wrapper), "one", "two words"], check=False, capture_output=True, text=True)
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(result.stdout.strip(), "engine: one two words")

            script.write_text("print('changed')\n", encoding="utf-8")
            drift = subprocess.run([str(wrapper)], check=False, capture_output=True, text=True)
            self.assertEqual(drift.returncode, 3)
            self.assertIn("tool script drift", drift.stderr)


if __name__ == "__main__":
    unittest.main()
