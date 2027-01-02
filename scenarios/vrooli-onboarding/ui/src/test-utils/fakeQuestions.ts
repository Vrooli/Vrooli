import { Code, ConnectError, type ConnectRouter } from "@connectrpc/connect";
import { OperatorInputKind } from "@vrooli/proto-types/setup/v1/operator_input_pb";
import { AnswerOutcomeStatus, OperatorInputsService } from "@vrooli/proto-types/vrooli-onboarding/v1/operatorinputs/operatorinputs_pb";
import type { Computer } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";

export interface FakeQuestionsOptions {
  /** What setup left open: the passphrase of the saved keys, or a yes to start with none. */
  question?: "passphrase" | "start-over";
  /** A refused answer comes without a sentence. */
  noReason?: boolean;
  /** The way to that computer is broken, so nobody tried the answer. */
  noWay?: boolean;
}

/** The passphrase that opens the made-up store. */
export const PASSPHRASE = " made-up words ";

const QUESTIONS = {
  passphrase: { id: "credential-store-access:passphrase", kind: OperatorInputKind.SECRET, title: "Open your saved keys", description: "Enter the passphrase you chose for this computer's keys. It is used once and never shown or saved." },
  "start-over": { id: "credential-store-start-over:confirm", kind: OperatorInputKind.CONFIRMATION, title: "Start with no saved keys", description: "This computer can't open its saved keys: they were locked with something only the computer they come from has. If this is that computer, restart it first. Otherwise say yes, then type them in again or bring them back from a recovery file. The locked ones are kept." },
};

/** What setup left open, in memory. The words are the server's own. */
export class FakeQuestions {
  open: (typeof QUESTIONS)[keyof typeof QUESTIONS][];
  /** Every answer that arrived, also a wrong one. */
  readonly answers: { requestId: string; value: string }[] = [];

  constructor(private readonly options: FakeQuestionsOptions, private readonly computer: () => Computer) {
    this.open = options.question ? [QUESTIONS[options.question]] : [];
  }

  routes = (router: ConnectRouter): void => {
    router.service(OperatorInputsService, {
      listOperatorInputs: () => ({ computer: this.computer(), requests: this.open.map((one) => ({ ...one, required: true, decision: "pending" })) }),
      resolveOperatorInputs: ({ answers }) => {
        if (this.options.noWay) throw new ConnectError("The way to that computer is closed", Code.Unavailable);
        const outcomes = answers.map(({ requestId, value }) => {
          this.answers.push({ requestId, value });
          const asked = this.open.find((one) => one.id === requestId);
          if (value !== (asked?.kind === OperatorInputKind.SECRET ? PASSPHRASE : "true")) return { requestId, status: AnswerOutcomeStatus.NOT_TAKEN, remediation: this.options.noReason ? "" : "That didn't open your saved keys." };
          this.open = this.open.filter((one) => one !== asked);
          return { requestId, status: AnswerOutcomeStatus.APPLIED };
        });
        return { computer: this.computer(), outcomes };
      },
    });
  };
}
