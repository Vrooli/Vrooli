import { useEffect, useRef, useState } from "react";
import { useQueryClient } from "@tanstack/react-query";
import { useTranslation } from "react-i18next";
import { Button } from "@vrooli/react-component-library/Button/2";
import { checkMCPServer, getMCPChecks, type PublicMCPChecksSnapshot } from "../api/monetization";
import { APIError } from "../lib/errors";
import { strings } from "../consts/strings";
import { useActionMutation, useActionQuery } from "../lib/actionQueries";

const P = strings.integrationsPanel.mcp;
const queryKey = ["integration-mcp-checks"];
const denied = (error: unknown) => error instanceof APIError && [401, 403].includes(error.status);

export default function PublicMCPChecks() {
  const [expanded, setExpanded] = useState(false);
  const [failed, setFailed] = useState<string[]>([]);
  const [active, setActive] = useState<string[]>([]);
  const [done, setDone] = useState(0);
  const run = useRef<AbortController>();
  useEffect(() => () => run.current?.abort(), []);
  const { t, i18n } = useTranslation();
  const client = useQueryClient();
  const saved = useActionQuery({
    queryKey, queryFn: getMCPChecks, enabled: expanded, gcTime: 0, retry: false,
    // Refresh saved evidence while visible without contacting any provider.
    refetchInterval: (query) => denied(query.state.error) ? false : 60_000,
    meta: { operation: "integrations.mcp.list" },
  });
  useEffect(() => {
    if (denied(saved.error)) run.current?.abort();
  }, [saved.error]);
  const check = useActionMutation({
    mutationFn: async (ids: string[]) => {
      const controller = new AbortController();
      run.current = controller;
      const { signal } = controller;
      setDone(0);
      setActive([]);
      const queue = [...ids];
      // Leave capacity on the Hub for another operator. Each response includes
      // a snapshot of all servers, but only the requested row belongs to this check.
      async function worker() {
        while (queue.length) {
          const id = queue.shift();
          if (!id || controller.signal.aborted) return;
          setActive((previous) => [...previous, id]);
          try {
            const rows = await checkMCPServer(id, signal);
            signal.throwIfAborted();
            const result = rows.find((row) => row.id === id);
            if (!result) throw new Error("Missing check result");
            await client.cancelQueries({ queryKey });
            signal.throwIfAborted();
            client.setQueryData<PublicMCPChecksSnapshot>(queryKey, (previous) => previous && ({
              ...previous,
              rows: previous.rows.map((row) => row.id === id ? result : row),
            }));
            setFailed((previous) => previous.filter((item) => item !== id));
          } catch (error) {
            if (signal.aborted) return;
            if (denied(error)) {
              controller.abort();
              client.removeQueries({ queryKey });
              throw error;
            }
            setFailed((previous) => previous.includes(id) ? previous : [...previous, id]);
          } finally {
            if (!signal.aborted) {
              setDone((n) => n + 1);
              setActive((previous) => previous.filter((item) => item !== id));
            }
          }
        }
      }
      await Promise.all([worker(), worker()]);
    },
    retry: false,
    meta: { operation: "integrations.mcp.check" },
  });

  const rows = saved.data?.rows ?? [];
  const issues = rows.filter((row) => row.state !== "protocol_ok" || failed.includes(row.id));
  const verifiedCount = rows.filter((row) => row.state === "protocol_ok").length;
  const ownerRequired = denied(saved.error) || denied(check.error);
  const busy = check.isPending;
  const reload = () => {
    check.reset();
    void saved.refetch();
  };
  return (
    <details className="mb-3 rounded-lg border border-wc-default p-3" onToggle={(event) => { setExpanded(event.currentTarget.open); }}>
      <summary className="cursor-pointer text-sm font-semibold">{t(P.title)}</summary>
      {expanded && <div className="mt-2 grid gap-3 text-sm">
        <p className="text-wc-text-muted">{t(P.hint)}</p>
        {ownerRequired || saved.isError ? <>
          <p role="alert">{t(ownerRequired ? strings.integrationsPanel.ownerRequired : P.unavailable)}</p>
          <Button type="button" size="sm" disabled={saved.isFetching || busy} onClick={reload}>{t(P.reload)}</Button>
        </> : saved.isLoading ? <p role="status">{t(P.loading)}</p> : <>
          <div className="flex flex-wrap items-center gap-2">
            <strong role="status">{busy
              ? t(P.progress, { done, total: check.variables.length })
              : t(P.verified, { verified: verifiedCount, total: rows.length })}</strong>
            {rows.length > 1 && <Button type="button" size="sm" disabled={busy}
              onClick={() => { check.mutate(rows.map((row) => row.id)); }}>{t(P.all)}</Button>}
            {issues.length > 0 && issues.length < rows.length && <Button type="button" size="sm" disabled={busy}
              onClick={() => { check.mutate(issues.map((row) => row.id)); }}>{t(P.retryIssues)}</Button>}
          </div>
          {rows.map((row) => (
            <div key={row.id} className="grid min-w-0 gap-1 border-t border-wc-default pt-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <strong dir="ltr">{row.id}</strong>
                <Button type="button" size="sm" disabled={busy}
                  aria-label={t(P.check) + " " + row.id} onClick={() => { check.mutate([row.id]); }}>
                  {t(busy && active.includes(row.id) ? P.checking : P.check)}
                </Button>
              </div>
              <span dir="ltr" className="break-all text-xs text-wc-text-muted">{row.endpoint}</span>
              {failed.includes(row.id) && <p role="alert">{t(P.failed)}</p>}
              <div role="status">
                {t(P[row.state])}
                {row.checked_at && <> · <time dateTime={row.checked_at}>{new Date(row.checked_at).toLocaleString(i18n.language)}</time></>}
              </div>
              <details>
                <summary className="cursor-pointer">{t(P.tools)} ({row.tools.length})</summary>
                <ul dir="ltr">{row.tools.map((tool) => <li className="break-all" key={tool}><code>{tool}</code></li>)}</ul>
              </details>
            </div>
          ))}
        </>}
      </div>}
    </details>
  );
}
