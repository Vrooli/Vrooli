import { SafetyFeedbackLabel, type SafetyFeedbackCase } from "@vrooli/proto-types/image-tools/v1/safety/safety_pb";
import { safetyClient } from "./safety";

export const FEEDBACK_ACTOR = "operator";

/** The UI's three judgements, mapped onto the wire enum. */
export type FeedbackChoice = "legitimate" | "confirmed" | "uncertain";

const CHOICE_LABEL: Record<FeedbackChoice, SafetyFeedbackLabel> = {
  legitimate: SafetyFeedbackLabel.FALSE_POSITIVE,
  confirmed: SafetyFeedbackLabel.CONFIRMED,
  uncertain: SafetyFeedbackLabel.UNCERTAIN,
};

/**
 * Record (or replace) the operator's judgement of one reviewed output. An empty
 * `outputRef` labels the job; a ref labels one variation.
 */
export async function recordSafetyFeedback(
  jobId: string,
  choice: FeedbackChoice,
  options: { outputRef?: string; note?: string } = {},
): Promise<SafetyFeedbackCase | undefined> {
  const resp = await safetyClient.recordSafetyFeedback({
    jobId,
    outputRef: options.outputRef?.trim() ?? "",
    label: CHOICE_LABEL[choice],
    note: options.note?.trim() ?? "",
    actor: FEEDBACK_ACTOR,
  });
  return resp;
}
