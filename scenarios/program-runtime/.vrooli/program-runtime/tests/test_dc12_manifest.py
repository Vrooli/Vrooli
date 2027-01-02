"""Check the candidate's browser fixture without running any device tasks."""

import hashlib
import json
from pathlib import Path
import subprocess
import unittest


ROOT = Path(__file__).resolve().parents[5]
SUITE = Path(__file__).resolve().parents[1] / "dc12-suite" / "manifest.json"
SOURCE = ROOT / "scenarios/device-control/fixtures/journey-site"


class BrowserJourneyContract(unittest.TestCase):
    def test_candidate_source_and_references(self):
        suite = json.loads(SUITE.read_text())
        source = suite["fixture_sources"]["browser_journey_site"]
        self.assertEqual(ROOT / source["path"], SOURCE)
        fingerprint = hashlib.sha256()
        for file in sorted(SOURCE.rglob("*")):
            if not file.is_file():
                continue
            for item in (file.relative_to(SOURCE).as_posix().encode(), file.read_bytes()):
                fingerprint.update(len(item).to_bytes(8, "big"))
                fingerprint.update(item)
        digest = fingerprint.hexdigest()
        self.assertEqual(source["fingerprint"], digest)

        def references(value):
            if isinstance(value, dict):
                if "fixture_source_id" in value:
                    yield value
                for child in value.values():
                    yield from references(child)
            elif isinstance(value, list):
                for child in value:
                    yield from references(child)

        total = 0
        for task in suite["tasks"]:
            bindings = list(references(task))
            self.assertEqual(len(bindings), 0 if task["surface"] == "device-only" else 1, task["id"])
            for binding in bindings:
                self.assertEqual(binding["fixture_source_id"], "browser_journey_site")
                self.assertEqual(binding["fixture_source_fingerprint"], digest, task["id"])
                total += 1
        self.assertEqual(total, 20)

    def test_home_title_matches_terminal_oracle(self):
        home = next(row for row in json.loads(SUITE.read_text())["tasks"] if row["id"] == "DC12-B01")
        probe = """
            import {startJourneySite} from './server.mjs';
            const fixture = await startJourneySite();
            try {
              const response = await fetch(fixture.origin + '/', {redirect: 'error'});
              if (!response.ok) throw new Error('fixture unavailable');
              const html = await response.text();
              process.stdout.write(html.match(/<title>([^<]+)<\\/title>/)[1]);
            } finally {
              await fixture.close();
            }
        """
        result = subprocess.run(
            ["node", "--input-type=module", "--eval", probe],
            cwd=SOURCE, text=True, capture_output=True, timeout=15, check=True,
        )
        self.assertEqual(result.stdout, home["terminal_assertion"]["expected"])
