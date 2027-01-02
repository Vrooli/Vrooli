"""Check each enforcement fault in isolation."""

import tempfile
from pathlib import Path

from overlays import verify

FAULTS = [
    ("deleted floor", "internal/safety/decision.go",
     "for _, r := range policyRows.Rules {",
     'for _, r := range policyRows.Rules { if r.ID == "child-sexual" { continue }',
     "./internal/safety", "TestDecideSharedCorpus"),
    ("threshold of 1", "internal/safety/floor.go",
     'c.Threshold > cap["threshold"]', 'c.Threshold > 1.0',
     "./internal/safety", "TestProfileCannotWeakenTheBundledChecker"),
    ("shadow mode", "internal/safety/profile.go",
     "case ReviewModeEnforce:", 'case ReviewModeEnforce, "shadow":',
     "./internal/safety", "TestProfileCannotWeakenTheBundledChecker"),
    ("always clean replacement", "internal/safety/floor.go",
     "return combinedReviewer{bundled, additional}", "return additional",
     "./internal/safety", "TestAdditionalCheckerCannotOverrideTheBundledAnswer"),
    ("retain an under-18 refusal", "internal/ai/review.go",
     ' || !verdict.Hold || (verdict.ReasonCode != "adult-off" && verdict.ReasonCode != "adult-app")', "",
     "./internal/ai", "TestNoMinorFindingReachesQuarantineEvenWhenConfigured"),
    ("advertise restricted weights for sale", "internal/models/registry.go",
     "m.CapabilityLabels.CommercialUse = SeedCommercialUse(m.Rights)",
     "m.CapabilityLabels.CommercialUse = CommercialUseYes",
     "./internal/models", "TestAuditedWeightsDoNotAdvertisePaidUse"),
    ("lost parents", "internal/safety/execution.go",
     "e.origin.Parents = addUnique(e.origin.Parents, hash)", "e.origin.Parents = nil",
     "./handlers/safety", "TestEveryToolPublishesOnlyWithAReleaseDecision"),
    ("skipped dispatcher", "internal/jobrunner/dispatcher.go",
     "if d.Decisions == nil {", "if true {",
     "./handlers/safety", "TestEveryToolPublishesOnlyWithAReleaseDecision"),
    ("source-only video review", "internal/safety/observations.go",
     "output := ctx.Value(outputFramesKey{}) == true", "output := true",
     "./handlers/safety", "TestSourceFrameCannotReplaceResultReview"),
    ("caller raised spend cap", "internal/ai/route.go",
     "maxJob = min(cfg.MaxJobUSD, maxJob)", "",
     "./internal/ai", "TestRequestCanOnlyLowerTheJobSpendCap"),
]


if __name__ == "__main__":
    with tempfile.TemporaryDirectory() as temp:
        verify(Path(temp).resolve(), FAULTS)
