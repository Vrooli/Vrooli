"""Browser acceptance for the blinded comparison diagnostics screen.

The check runs a disposable local server with the real comparison handler
against a retained, read-only rejected Forge job attached only to a freshly
created disposable corpus database. Nothing is mocked and there is no fixture
fallback: both MODEL_FORGE_ROOT and PROSE_STUDIO_COMPARISON_REPLAY are required
and missing or mismatched retained evidence fails closed. Only the pinned
plan, dataset manifest references, and read-only Forge job state are read from
the retained job. The supplied redacted evaluation is read in memory and never
copied into the repository or printed.

Run after building the UI, for example:

    cd scenarios/prose-studio
    MODEL_FORGE_ROOT=/path/to/model-forge \\
    PROSE_STUDIO_COMPARISON_REPLAY=voice-retained-id \\
    CHROMIUM_BIN=/path/to/chromium \\
    python3 -B scripts/check_comparison_diagnostics.py \\
      ui/dist /tmp/prose5/acceptance/comparison-diagnostics \\
      --evaluation /path/to/redacted/evaluation.json
"""

import argparse
import json
import os
from pathlib import Path

from playwright.sync_api import sync_playwright

from check_studio import ROOT
from comparison_browser import check_width
from comparison_evidence import read_evidence, read_retained_job
from comparison_store import (
    assert_no_votes_or_promotion,
    attach_retained_job,
    browser_fixture,
    create_author_guide_corpus,
)


def main() -> None:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("dist", type=Path)
    parser.add_argument("output", type=Path)
    parser.add_argument(
        "--evaluation",
        required=True,
        type=Path,
        help="read-only redacted evaluation.json with held-out outputs",
    )
    args = parser.parse_args()

    env_root = os.environ.get("MODEL_FORGE_ROOT", "").strip()
    env_job = os.environ.get("PROSE_STUDIO_COMPARISON_REPLAY", "").strip()
    if not env_root or not env_job:
        raise RuntimeError(
            "both MODEL_FORGE_ROOT and PROSE_STUDIO_COMPARISON_REPLAY are required; "
            "there is no mock or fixture mode"
        )
    root = Path(env_root)
    job_id = env_job

    evaluation_path = args.evaluation.resolve(strict=True)
    evaluation, diagnostics = read_evidence(evaluation_path)
    plan_path, manifest_path = read_retained_job(evaluation, root, job_id)
    print(
        "REAL RETAINED MODE: no routes are mocked; read-only replay uses the "
        "real comparison handler and a read-only rejected Forge job.",
        flush=True,
    )
    print(
        f"Evidence aggregates: evaluated={diagnostics['evaluated']} "
        f"bothPassed={diagnostics['bothPassed']} "
        f"neitherPassed={diagnostics['neitherPassed']} "
        f"split={diagnostics['split']} issues={diagnostics['issues']}",
        flush=True,
    )
    screen_copy = json.loads(
        (ROOT / "ui/src/i18n/locales/en.json").read_text(encoding="utf-8")
    )["studioTraining"]
    copy = {**screen_copy, **screen_copy["comparisonChecks"]}
    with browser_fixture(args.dist.resolve(strict=True)) as (base, go_tmp):
        corpus_id = create_author_guide_corpus(base)
        fixture_db = attach_retained_job(
            go_tmp, corpus_id, job_id, plan_path, manifest_path
        )
        with sync_playwright() as playwright:
            browser = playwright.chromium.launch(
                executable_path=os.environ.get("CHROMIUM_BIN")
            )
            try:
                for width in (1440, 390, 320):
                    check_width(
                        browser,
                        base,
                        args.output,
                        corpus_id,
                        job_id,
                        copy,
                        width,
                        evaluation=evaluation,
                        expected_diagnostics=diagnostics,
                        fixture_db=fixture_db,
                    )
            finally:
                browser.close()
        assert_no_votes_or_promotion(
            fixture_db, job_id, diagnostics["evaluated"]
        )
    print("PASS comparison diagnostics acceptance (real retained mode)", flush=True)


if __name__ == "__main__":
    main()
