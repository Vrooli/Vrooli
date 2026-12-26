import { FIXTURE_CHECK_THRESHOLDS } from "../component/fixtureCheckRules.generated";

export function touchTargetMinimum(): number {
  const touch = FIXTURE_CHECK_THRESHOLDS.touch;
  return touch.profileMinimumPixels[touch.defaultProfile];
}
