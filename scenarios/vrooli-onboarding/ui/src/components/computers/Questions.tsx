import { type OperatorInputRequest, OperatorInputKind as Kind } from "@vrooli/proto-types/setup/v1/operator_input_pb";
import type { ComputerCard } from "@vrooli/proto-types/vrooli-onboarding/v1/computers/computers_pb";
import { PasswordInput } from "@vrooli/react-component-library/PasswordInput/2";
import { useState } from "react";
import { selectors } from "../../consts/selectors";
import { useMayChange } from "../../hooks/useLibrary";
import { useAnswer, useQuestions } from "../../hooks/useQuestions";
import { t } from "../../i18n";
import { mayWorkOn } from "../../lib/computers";
import { sentence } from "../../lib/words";
import { Press } from "../pieces/controls";
import { Note } from "../pieces/words";

/** What setup on this computer could not decide by itself. It says what is lost, and each question has one answer. */
export function Questions({ card }: { card: ComputerCard }) {
  const { data = [], isError } = useQuestions(card);
  if (isError) return <Note tone="bad" icon="mind">{t("questions.notSeen")}</Note>;
  return data.map((question) => <Question key={question.id} card={card} question={question} />);
}

function Question({ card, question: { id, kind, title, description } }: { card: ComputerCard; question: OperatorInputRequest }) {
  const { busy, wrong, answer } = useAnswer(card.target);
  const mayChange = useMayChange();
  const limited = !mayWorkOn(card);
  const off = busy || limited || !mayChange;
  return (
    <section className="question" aria-label={title}>
      <h2>{title}</h2>
      <p>{sentence(description)}</p>
      {kind === Kind.SECRET
        ? <Secret busy={off} onAnswer={(value) => { void answer(id, value); }} />
        : kind === Kind.CONFIRMATION ? <div className="acts"><Press look="main" disabled={off} onClick={() => { void answer(id, "true"); }}>{title}</Press></div> : null}
      <div aria-live="polite">
        {wrong ? <Note tone="bad" icon="mind">{sentence(wrong)}</Note> : null}
        {busy || !limited ? null : <Note icon="lock">{t("change.lookOnly")}</Note>}
      </div>
    </section>
  );
}

/** What is typed lives in this field until it is sent, and nowhere after that. */
function Secret({ busy, onAnswer }: { busy: boolean; onAnswer: (value: string) => void }) {
  const [value, setValue] = useState("");
  const send = (): void => {
    if (busy || !value) return;
    setValue("");
    onAnswer(value);
  };
  return (
    <>
      <div className="field">
        <PasswordInput testId={selectors.computers.answer} size="lg" name="answer" label={t("questions.typeHere")} optionalLabel="" autoComplete="off" spellCheck={false} data-1p-ignore data-lpignore="true" value={value} onValueChange={setValue} onKeyDown={({ key }) => { if (key === "Enter") send(); }} revealLabel={t("keys.showTyped")} concealLabel={t("keys.hideTyped")} />
      </div>
      <div className="acts"><Press look="main" disabled={busy || !value} onClick={send}>{t("questions.open")}</Press></div>
    </>
  );
}
