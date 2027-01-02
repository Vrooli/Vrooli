import { Button, Locked, Note, isLocked, useCompute } from "@vrooli/compute-ui";
import type { UseQueryResult } from "@tanstack/react-query";
import { WifiOff } from "lucide-react";

import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

/**
 * Says when what is on screen has stopped being updated, and since when, or
 * that it never arrived. Through the tunnel it may only need a sign-in, and
 * then it offers that. Silent while everything is fresh.
 */
export function StaleNote({ query }: { query: Pick<UseQueryResult, "data" | "error" | "isError" | "isFetching" | "dataUpdatedAt" | "refetch"> }) {
  const { t } = useTranslation();
  const { f } = useCompute();
  if (!query.isError) return null;
  if (isLocked(query.error)) return <div className="cm-stale cm-locked"><Locked /></div>;
  return (
    <div className="cm-stale" role="status">
      <Note hot icon={WifiOff}>{query.data === undefined ? t(strings.common.cantLoad) : t(strings.common.old, { when: f.when(new Date(query.dataUpdatedAt)) })}</Note>
      <Button busy={query.isFetching} onClick={() => { void query.refetch(); }}>{t(strings.common.tryNow)}</Button>
    </div>
  );
}
