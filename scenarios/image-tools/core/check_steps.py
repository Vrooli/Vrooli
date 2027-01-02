"""Verify the loss and replay regressions against individual Go overlays."""

import tempfile
from pathlib import Path

from overlays import verify

FAULTS = [
    ("B1 truncated page", "internal/cleanup/retention.go",
     "ListManagedOutputs(ctx, jobLimit+1)", "ListManagedOutputs(ctx, jobLimit)",
     "./internal/cleanup", "TestBoundedSweepCannotRemoveSharedPinnedResult"),
    ("B1 ignored revision claim", "internal/jobs/retention.go",
     'if err := recordUse(ctx, tx, ref, false); err != nil {',
     'if revision != "" {return nil}; if err := recordUse(ctx, tx, ref, false); err != nil {',
     "./internal/jobs", "TestRetentionGroupsAllReferencesBeforeTakingOnePage"),
    ("B2 missing receipt", "internal/steps/instant.go",
     "Payload: payload,", "Payload: payload[:0],",
     "./handlers/ops", "TestInstantJobRecordsReplayableInputs"),
    ("B3 missing seed zero", "handlers/ai/params.go",
     'm["seed"] = strconv.FormatInt(seed, 10)',
     'if seed != 0 {m["seed"] = strconv.FormatInt(seed, 10)}',
     "./handlers/ai", "TestZeroSeedIsReproducible"),
]


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as temp:
        verify(Path(temp).resolve(), FAULTS)
