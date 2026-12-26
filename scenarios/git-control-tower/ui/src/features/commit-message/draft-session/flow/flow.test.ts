import { runFormalReplay } from "./generated/replay.helper";
import { transitionDraftSession } from "./transition";
import { draftSessionPhaseFormalFixtures } from "./fixtures";

runFormalReplay({
  transition: transitionDraftSession,
  fixtures: draftSessionPhaseFormalFixtures,
});
