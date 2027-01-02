"""Pytest bridge for OBS1's real local report and absent-session consumer checks."""
from __future__ import annotations

import os
import subprocess
from pathlib import Path

ROOT = Path(__file__).resolve().parents[4]
REPORT_DIR = Path.home() / '.vrooli/research/topics/experience-engineering/runs/steward-raise-ux-tooling-20261204/evidence/real-session-reports/web-console'


def run_vitest(test_name: str, *, real_report: bool) -> None:
    env = os.environ.copy()
    if real_report:
        assert (REPORT_DIR / 'friction-report.json').is_file(), 'run work/OBS1/real-session-reports.py first'
        env['OBS1_REAL_REPORT_DIR'] = str(REPORT_DIR)
    result = subprocess.run(
        ['pnpm', 'exec', 'vitest', 'run', 'src/components/ObservedBehaviorPanel.test.tsx', '-t', test_name],
        cwd=ROOT / 'scenarios/experience-manager/ui', env=env,
        text=True, capture_output=True, check=False,
    )
    assert result.returncode == 0, result.stdout + result.stderr


def test_obs1_real_report_rendering() -> None:
    run_vitest('renders real OBS1 report findings with their session and build references', real_report=True)


def test_obs1_not_evaluated_negative() -> None:
    run_vitest('marks a valid report with no sessions as not evaluated', real_report=False)
