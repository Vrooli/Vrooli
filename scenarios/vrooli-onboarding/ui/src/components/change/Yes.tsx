import { type ComponentProps, useRef } from "react";
import type { Reading } from "../../hooks/useReading";
import { useNotice } from "../../hooks/useNotice";
import { t } from "../../i18n";
import { Act } from "../pieces/controls";
import { Note } from "../pieces/words";

export const ChangedMeanwhile = ({ reading }: { reading: Reading }) => (
  <div aria-live="polite">{reading.changed && (reading.roomNow
    ? <Note>{t("plan.roomNow")}</Note>
    : <Note icon="mind">{t("plan.changedMeanwhile")}</Note>)}</div>
);

/** The yes to the plan above it. A press that began on another plan does nothing. */
export function Yes({ reading, onPress, disabled, ...rest }: { reading: Reading } & ComponentProps<typeof Act>) {
  const began = useRef<string>();
  const say = useNotice();
  const begin = (): void => { began.current = reading.content; };
  return (
    <span className="yes" onPointerDownCapture={begin} onKeyDownCapture={begin}>
      <Act {...rest} disabled={disabled || !reading.content || !reading.settled} onPress={() => {
        const same = began.current === undefined || began.current === reading.content;
        began.current = undefined;
        if (same) onPress();
        else say({ text: t("plan.changedMeanwhile") });
      }} />
    </span>
  );
}
