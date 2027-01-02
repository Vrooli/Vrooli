import { useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import type { TerminalTarget } from "../../api/targets";
import { invalidateBusinessAccountData } from "../../hooks/useBusinessAccountData";
import { clearReturn, fingerprint, loadReturn, saveReturn, type ModelDraft } from "./modelReturn";

interface ReturnOptions {
  workspace?: string | null;
  context: string;
  open: boolean;
  settingsOpen?: boolean;
  targets?: readonly TerminalTarget[];
  ready: boolean;
  reopen?: (target: TerminalTarget) => void;
  restore: (draft: ModelDraft, options: boolean) => void;
  reload: () => void;
}

type Pending = NonNullable<Awaited<ReturnType<typeof loadReturn>>>;

export function useModelReturn({ workspace, context, open, settingsOpen, targets, ready, reopen, restore, reload }: ReturnOptions) {
  const queryClient = useQueryClient();
  const cold = useRef(true);
  const visit = useRef<{ record?: string } | null>(null);
  const [pending, setPending] = useState<Pending>();

  // Only a cold mount may reopen settings. A live visit keeps its picker,
  // including free-form search text, in memory.
  useEffect(() => {
    if (!cold.current || !workspace || !reopen || !targets) return;
    let disposed = false;
    void loadReturn(workspace).then(result => {
      if (disposed || !cold.current) return;
      cold.current = false;
      if (!result || result.saved.expires <= Date.now()) return;
      const target = targets.find(item => item.id === result.saved.target && item.available);
      if (!target) return;
      visit.current = { record: result.record };
      setPending(result);
      reopen(target);
    });
    return () => { disposed = true; };
  }, [workspace, reopen, targets]);

  useEffect(() => {
    if (!visit.current || (open && settingsOpen !== false)) return;
    if (visit.current.record) clearReturn(visit.current.record);
    visit.current = null;
    if (!open) {
      setPending(undefined);
      return;
    }
    void invalidateBusinessAccountData(queryClient);
    reload();
  }, [open, settingsOpen, reload, queryClient]);

  useEffect(() => {
    if (!pending || !ready || settingsOpen || !open) return;
    let disposed = false;
    void fingerprint(context).then(identity => {
      if (disposed) return;
      setPending(undefined);
      if (identity === pending.saved.context && pending.saved.expires > Date.now()) {
        restore(pending.saved.draft, pending.saved.options);
      }
    }, () => { if (!disposed) setPending(undefined); });
    return () => { disposed = true; };
  }, [pending, ready, settingsOpen, open, context, restore]);

  function suspend(target: string, draft: ModelDraft | undefined, options: boolean) {
    cold.current = false;
    const current: { record?: string } = {};
    visit.current = current;
    if (workspace && draft) {
      void saveReturn(workspace, context, target, draft, options).then(record => {
        if (current === visit.current) current.record = record;
        else clearReturn(record);
      }).catch(() => { /* The live drawer still works without Web Crypto or storage. */ });
    }
  }

  return { suspend, recovering: Boolean(pending) };
}
