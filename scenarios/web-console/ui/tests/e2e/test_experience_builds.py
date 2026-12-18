"""Keep paired previews honest without building or capturing a browser."""
from pathlib import Path
from runpy import run_path
from unittest.mock import patch
import unittest


class ExperienceBuilds(unittest.TestCase):
    def test_only_hub_varies_in_paired_review(self):
        run = run_path(str(Path(__file__).with_name("stream-recovery.py")))["run_experience"]
        with patch("subprocess.run") as execute, patch("builtins.print"):
            run("all", None, ("installed", "button-draft"))
        builds = []
        reviews = []
        for call in execute.call_args_list:
            command = call.args[0]
            env = call.kwargs["env"]
            if command[0] == "node":
                builds.append((command[-1], env["WC_DRAWER_DRAFT"]))
            else:
                reviews.append((command[-1].name, Path(env["WC_REVIEW_BUILD"]).name,
                                Path(env["WC_REVIEW_HUB"]).parent.name))
        self.assertCountEqual(builds, [("archive", "0"), ("console", "0"), ("hub", "0"), ("hub", "1")])
        self.assertEqual(reviews, [
            ("check-archive.py", "installed", "installed"),
            ("check-packet.py", "installed", "installed"),
            ("check-packet.py", "installed", "button-draft"),
        ])
