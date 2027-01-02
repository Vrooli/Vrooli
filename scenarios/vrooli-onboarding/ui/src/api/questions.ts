import { type CallOptions, createClient, type Transport } from "@connectrpc/connect";
import { AnswerOutcomeStatus, OperatorInputsService } from "@vrooli/proto-types/vrooli-onboarding/v1/operatorinputs/operatorinputs_pb";
import { t } from "../i18n";
import { ownAnswer } from "./answer";

/**
 * What setup could not decide by itself, on any computer. An answer can be a passphrase: it goes through
 * `answer` to that computer, and is never kept here or handed to the query cache.
 */
export function questionsApi(transport: Transport) {
  const inputs = createClient(OperatorInputsService, transport);
  return {
    open: async (target: string, options?: CallOptions) => ownAnswer(target)(await inputs.listOperatorInputs({ target }, options)).requests.filter((one) => one.decision !== "declined"),
    /** Nothing when it was right. Otherwise why it was not, in a sentence. What could not be tried is an error. */
    answer: async (target: string, requestId: string, value: string): Promise<string | undefined> => {
      const { outcomes } = ownAnswer(target)(await inputs.resolveOperatorInputs({ target, answers: [{ requestId, value }] }));
      const refused = outcomes.find((one) => one.requestId === requestId && one.status === AnswerOutcomeStatus.NOT_TAKEN);
      return refused && (refused.remediation || t("questions.wrong"));
    },
  };
}
