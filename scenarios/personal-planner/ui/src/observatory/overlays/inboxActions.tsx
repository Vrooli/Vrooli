import { useCallback } from "react";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { NothingFits, useTriage, type Triaged, type TriageOptions } from "../data/inbox";
import { reasonOf } from "../data/rpcErrors";
import { dayShort } from "../model/format";
import type { InboxEntry, TriageKey } from "../model/inbox";
import { hm } from "../model/time";
import { useToast } from "../state/toast";
import { Rich } from "./Rich";

const copy = strings.observatory.inbox;
/** Decisions whose confirmation says where the item landed. */
const PLACED: ReadonlySet<TriageKey> = new Set(["sched", "move"]);

/**
 * One Inbox decision as the owner experiences it: the server records it, a
 * toast says where the item went, and Undo puts it back. Returns the result,
 * or null when it did not save (the toast already said why).
 */
export function useDecide() {
  const { t } = useTranslation();
  const toast = useToast();
  const triage = useTriage();
  return useCallback(async (e: InboxEntry, action: TriageKey, opts: TriageOptions = {}): Promise<Triaged | null> => {
    try {
      const done = await triage(e, action, opts);
      const name = t(copy.action[action]);
      const back = done.undo;
      // An answer to a promise has no Undo here: the promise keeps that history.
      const undo = back ? () => { back().catch((error: unknown) => toast(t(copy.toast.failed, { message: reasonOf(error) }))); } : undefined;
      const when = done.date && PLACED.has(action) ? `${dayShort(done.date)}${done.start !== undefined ? ` ${hm(done.start)}` : ""}` : "";
      const k = when ? copy.toast.triagedAt : back ? copy.toast.triaged : copy.toast.answered;
      toast(<Rich k={k} values={{ title: e.title, action: name, when }} />, { undo });
      return done;
    } catch (error) {
      toast(error instanceof NothingFits
        ? t(copy.toast.nothingFits, { reason: error.message })
        : t(copy.toast.failed, { message: reasonOf(error) }));
      return null;
    }
  }, [triage, toast, t]);
}
