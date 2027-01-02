import { StepState } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { t } from "../../i18n";
import type { SubjectProgress } from "../../lib/plan";
import { sentence } from "../../lib/words";
import { Tick } from "../pieces/icons";
import { Dozen } from "../pieces/lists";

const LOOK: Record<StepState, { data?: string; word: string }> = {
  [StepState.UNSPECIFIED]: { word: "step.next" },
  [StepState.WAITING]: { word: "step.next" },
  [StepState.WORKING]: { data: "working", word: "step.working" },
  [StepState.DONE]: { data: "done", word: "step.done" },
  [StepState.FAILED]: { data: "failed", word: "step.failed" },
  [StepState.BLOCKED]: { word: "step.blocked" },
};

/** How far each app is, in words. */
export const Steps = ({ rows, done }: { rows: SubjectProgress[]; /** The word for a finished one, when it is not an app that works now. */ done?: string }) => <Dozen name="steps" className="steps" items={rows} render={(row) => <Row key={row.id} row={row} done={done} />} />;

function Row({ row, done }: { row: SubjectProgress; done?: string }) {
  const { data, word } = LOOK[row.state];
  return (
    <li data-state={data}>
      <i aria-hidden="true">{row.state === StepState.DONE ? <Tick /> : null}</i>
      <b>{row.name}</b>
      <span>{row.state === StepState.DONE && done ? done : t(word)}</span>
      {row.failed ? <p>{[row.failed.error, row.failed.nextAction].filter(Boolean).map(sentence).join(" ")}</p> : null}
    </li>
  );
}
