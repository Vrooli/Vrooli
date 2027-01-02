import { type Lift, LiftKind, type Wish } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { lifted, subjectOf } from "../../api/wishes";
import { t } from "../../i18n";
import { sentence } from "../../lib/words";
import { Press } from "../pieces/controls";

/** What the button says. A kind we do not know yet gets no button: nobody can agree to what we cannot name. */
function wordFor({ appId, kind }: Lift, wishes: Wish[]): string | undefined {
  switch (kind) {
    case LiftKind.SET_MINE_ASIDE: return t("plan.mineBeside");
    case LiftKind.TRY_AGAIN: return t("plan.tryItAgain");
    case LiftKind.WITHOUT_COPY: return t(wishes.some((one) => one.wish.case === "updateApp" && subjectOf(one) === appId) ? "plan.updateWithoutCopy" : "plan.withoutCopy");
    default: return undefined;
  }
}

/** Something in the way that a person may allow. What that means for them, and one quiet button. */
export function Allow({ lift, wishes, onAllow }: { lift: Lift; wishes: Wish[]; onAllow?: (wishes: Wish[]) => void }) {
  const word = wordFor(lift, wishes);
  return (
    <div className="allow">
      <p className="fine">{sentence(lift.sentence)}</p>
      {word && onAllow ? <Press small onClick={() => { onAllow(wishes.map((one) => lifted(one, lift))); }}>{word}</Press> : null}
    </div>
  );
}
