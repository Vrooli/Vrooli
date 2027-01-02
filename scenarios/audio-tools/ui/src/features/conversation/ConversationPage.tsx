import { useEffect, useRef, useState, type FormEvent } from "react";
import { useQuery } from "@tanstack/react-query";
import { useOutletContext } from "react-router-dom";
import { GPTLiveSessionClient, type GPTLiveSessionEvent } from "@vrooli/audio-capture-browser";
import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";
import type { AppNavigationGuard } from "../../components/AppShell";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Panel } from "../../components/ui/panel";
import { strings } from "../../consts/strings";
import { useTranslation } from "../../i18n";
import { getConversationAvailability, parseBudgetMicros } from "./api";

type Phase = "idle" | "connecting" | "live" | "stopped" | "disconnected" | "contextUnconfirmed";
type Turn = { id: string; speaker: "user" | "assistant"; text: string };

const copy = strings.conversation;
const handoffUnavailable = "duplex_handoff_unavailable";
const fieldStyle = "h-12 w-full rounded-control border border-app-border bg-app-surface px-3 text-app-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-app-focus/60";

export function ConversationPage() {
  const { t, i18n } = useTranslation();
  const navigationGuard = useOutletContext<AppNavigationGuard | null>();
  const availability = useQuery({
    queryKey: ["duplex-readiness"],
    queryFn: ({ signal }) => getConversationAvailability(signal),
    retry: false,
  });
  const [phase, setPhase] = useState<Phase>("idle");
  const [receipt, setReceipt] = useState("");
  const [budget, setBudget] = useState("");
  const [selectedId, setSelectedId] = useState("");
  const [approvedRoute, setApprovedRoute] = useState("");
  const [agreedMicros, setAgreedMicros] = useState(0);
  const [muted, setMuted] = useState(false);
  const [turns, setTurns] = useState<Turn[]>([]);
  const [handoff, setHandoff] = useState<{ id: string; visible: boolean } | null>(null);
  const session = useRef<GPTLiveSessionClient | null>(null);
  const statusLine = useRef<HTMLParagraphElement>(null);
  const receiptField = useRef<HTMLInputElement>(null);
  const active = phase === "connecting" || phase === "live";
  const ready = !availability.isError && availability.data?.status === "available" ? availability.data : undefined;
  const route = ready?.routes?.find((item) => item.id === selectedId) ?? ready;
  const local = route?.kind === "local";
  const routeKey = JSON.stringify([route?.id, route?.provider, route?.model]);
  const confirmed = approvedRoute === routeKey;
  const budgetMicros = local ? 0 : parseBudgetMicros(budget);
  const withinLimit = route && budgetMicros >= route.minBudgetMicros && budgetMicros <= route.maxBudgetMicros;
  const canStart = !availability.isFetching && (local || (withinLimit && confirmed && !!receipt.trim()));
  const usd = new Intl.NumberFormat(i18n.language, {
    style: "currency", currency: "USD", maximumFractionDigits: 6,
  });
  const money = (micros: number) => usd.format(micros / 1_000_000);

  useEffect(() => {
    function stopForDeparture() {
      setReceipt("");
      setApprovedRoute("");
      const current = session.current;
      if (!current) return;
      session.current = null;
      current.close();
      setPhase("stopped");
    }

    function onVisibilityChange() {
      if (document.hidden) stopForDeparture();
    }

    const unregister = navigationGuard?.registerBeforePageChange(() => {
      stopForDeparture();
      return false;
    });
    document.addEventListener("visibilitychange", onVisibilityChange);
    window.addEventListener("pagehide", stopForDeparture);
    return () => {
      unregister?.();
      document.removeEventListener("visibilitychange", onVisibilityChange);
      window.removeEventListener("pagehide", stopForDeparture);
      const current = session.current;
      session.current = null;
      current?.close();
    };
  }, [navigationGuard]);

  useEffect(() => {
    if (phase === "connecting") statusLine.current?.focus();
    if (phase === "disconnected" || phase === "stopped" || phase === "contextUnconfirmed") receiptField.current?.focus();
  }, [phase]);

  function finish(next: "stopped" | "disconnected" | "contextUnconfirmed") {
    const current = session.current;
    session.current = null;
    current?.close();
    if (next === "contextUnconfirmed") {
      setReceipt("");
      setApprovedRoute("");
    }
    setPhase(next);
  }

  function receive(client: GPTLiveSessionClient, event: GPTLiveSessionEvent) {
    if (session.current !== client) return;
    if (event.Type === "audio_response_context_unconfirmed" ||
      (event.Type === "closed" && event.Closed?.Reason === "interrupted-context-unconfirmed")) {
      finish("contextUnconfirmed");
      return;
    }
    if (event.Type === "closed") {
      finish("stopped");
      return;
    }
    if (event.Type === "tool" && event.Tool?.Name === handoffUnavailable && event.EventID) {
      const id = event.EventID;
      setHandoff((previous) => previous?.id === id ? previous : { id, visible: true });
      return;
    }
    const transcript = event.Type === "transcript_final" ? event.TranscriptFinal : undefined;
    const response = event.Type === "assistant_final" ? event.AssistantFinal : undefined;
    const value = transcript?.Text ?? response?.Text;
    if (event.EventID && value) {
      const turn: Turn = { id: event.EventID, text: value.slice(0, 8_000), speaker: transcript ? "user" : "assistant" };
      setTurns((previous) => previous.some((entry) => entry.id === turn.id)
        ? previous
        : [...previous.slice(-59), turn]);
    }
  }

  function start(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (session.current || !ready || !route || !canStart) return;

    const client = new GPTLiveSessionClient({
      url: ready.socketUrl,
      onEvent: (event) => receive(client, event),
      onError: () => {
        if (session.current === client) finish("disconnected");
      },
    });
    session.current = client;
    setPhase("connecting");
    setAgreedMicros(budgetMicros);
    setMuted(false);
    setTurns([]);
    setHandoff(null);
    setReceipt("");
    setApprovedRoute("");
    void client.start({
      ...(route.id ? { route_id: route.id } : {}),
      provider_id: route.provider,
      model: route.model,
      voice: "",
      language: "",
      remote_allowed: !local,
      consent: !local,
      consent_receipt: local ? "" : receipt.trim(),
      budget_micros: budgetMicros,
    }).then(() => {
      if (session.current === client) setPhase("live");
    }).catch(() => {
      if (session.current === client) finish("disconnected");
    });
  }

  function dismissHandoff() {
    setHandoff((previous) => previous && { ...previous, visible: false });
  }

  function interrupt() {
    dismissHandoff();
    try {
      session.current?.bargeIn();
    } catch {
      finish("disconnected");
    }
  }

  function toggleMute() {
    session.current?.mute(!muted);
    setMuted(!muted);
  }

  let status: typeof copy[keyof typeof copy] | typeof strings.common.loading = copy.unavailable;
  if (phase === "disconnected" && agreedMicros === 0 && ready) status = copy.localDisconnected;
  else if (active || (ready && phase !== "idle")) status = copy[phase];
  else if (availability.isError) status = copy.checkFailed;
  else if (availability.isPending) status = strings.common.loading;
  else if (ready) status = copy.available;
  else if (availability.data.status === "sign-in") status = copy.signIn;
  else if (availability.data.status === "unsupported-browser") status = copy.unsupportedBrowser;

  return (
    <div className="mx-auto flex w-full max-w-3xl flex-col gap-6">
      <PageHeader title={t(copy.title)} description={t(copy.description)} />
      <Panel title={t(copy.setup)}>
        <p ref={statusLine} tabIndex={-1} role="status" className="text-sm text-app-muted-foreground">{t(status)}</p>
        {active ? (
          <div className="mt-4 grid gap-4">
            <p className="text-sm">{agreedMicros === 0 ? t(copy.localDestination) : t(copy.approvedBudget, { amount: money(agreedMicros) })}</p>
            <div className="flex flex-wrap gap-2">
              <Button type="button" variant="secondary" aria-pressed={muted} disabled={phase !== "live"} onClick={toggleMute}>
                {t(copy.mute)}
              </Button>
              <Button type="button" variant="secondary" disabled={phase !== "live"} onClick={interrupt}
                aria-describedby={session.current?.interruptEndsSession ? "conversation-legacy-interrupt-help" : undefined}>
                {t(copy.interrupt)}
              </Button>
              <Button type="button" variant="danger" onClick={() => finish("stopped")}>
                {t(copy.stop)}
              </Button>
            </div>
            {session.current?.interruptEndsSession && (
              <p id="conversation-legacy-interrupt-help" className="text-sm text-app-muted-foreground">{t(copy.interruptEndsSession)}</p>
            )}
          </div>
        ) : ready && route ? (
          <form onSubmit={start} autoComplete="off" className="mt-4 grid gap-4">
            {ready.routes && ready.routes.length > 1 && (
              <div className="grid gap-2">
                <label className="text-sm font-medium" htmlFor="conversation-route">{t(copy.route)}</label>
                <select id="conversation-route" className={fieldStyle} value={route.id}
                  onChange={(event) => {
                    setSelectedId(event.target.value);
                    setReceipt("");
                    setBudget("");
                    setApprovedRoute("");
                  }}>
                  {ready.routes.map((item) => (
                    <option key={item.id} value={item.id}>
                      {item.kind === "local" ? t(copy.local) : item.provider} · {item.model}
                    </option>
                  ))}
                </select>
              </div>
            )}
            {local ? <p className="text-sm">{t(copy.localDestination)}</p> : <>
              <p className="text-sm">{t(copy.destination, { provider: route.provider, model: route.model })}</p>
              <div className="grid gap-2">
                <label className="text-sm font-medium" htmlFor="conversation-receipt">{t(copy.receipt)}</label>
                <input id="conversation-receipt" ref={receiptField} className={fieldStyle} type="password" required
                  autoComplete="off" maxLength={4096} aria-describedby="conversation-receipt-help" value={receipt}
                  onChange={(event) => { setReceipt(event.target.value); setApprovedRoute(""); }} />
                <p id="conversation-receipt-help" className="text-sm text-app-muted-foreground">{t(copy.receiptHelp)}</p>
              </div>
              <div className="grid gap-2 sm:max-w-64">
                <label className="text-sm font-medium" htmlFor="conversation-budget">{t(copy.budget)}</label>
                <input id="conversation-budget" className={fieldStyle} type="number" required min={(route.minBudgetMicros / 1_000_000).toFixed(6)}
                  max={(route.maxBudgetMicros / 1_000_000).toFixed(6)} step="0.000001" inputMode="decimal"
                  aria-describedby="conversation-budget-help" value={budget}
                  onChange={(event) => { setBudget(event.target.value); setApprovedRoute(""); }} />
                <p id="conversation-budget-help" className="text-sm text-app-muted-foreground">
                  {t(copy.budgetHelp, { min: money(route.minBudgetMicros), max: money(route.maxBudgetMicros) })}
                </p>
              </div>
              <label className="flex min-h-11 items-center gap-3 text-sm">
                <input type="checkbox" className="size-4 shrink-0 accent-app-primary" required
                  disabled={!withinLimit || !receipt.trim()} checked={confirmed}
                  onChange={(event) => setApprovedRoute(event.target.checked ? routeKey : "")} />
                {withinLimit ? t(copy.confirmAmount, { amount: money(budgetMicros) }) : t(copy.confirm)}
              </label>
            </>}
            <Button className="justify-self-start" type="submit" disabled={!canStart}>
              {t(phase === "contextUnconfirmed" ? copy.startFresh : phase === "disconnected" ? copy.reconnect : copy.start)}
            </Button>
          </form>
        ) : !availability.isPending && availability.data?.status !== "unsupported-browser" ? (
          <Button className="mt-4" type="button" variant="secondary" onClick={() => void availability.refetch()} disabled={availability.isFetching}>
            {t(copy.checkAgain)}
          </Button>
        ) : null}
      </Panel>
      {handoff?.visible && (
        <Panel title={t(copy.handoffTitle)}>
          <p role="status" className="text-sm text-app-muted-foreground">{t(copy.handoffDetail)}</p>
          <Button className="mt-3" type="button" variant="secondary" onClick={dismissHandoff}>
            {t(copy.handoffDismiss)}
          </Button>
        </Panel>
      )}
      {(active || turns.length > 0) && (
        <Panel title={t(copy.transcript)}>
          <div role="log" aria-label={t(copy.transcript)} className="space-y-3">
            {turns.map((turn) => (
              <div key={turn.id} className="rounded-control bg-app-surface-muted p-3">
                <p className="text-sm font-medium">{t(copy[turn.speaker])}</p>
                <p className="mt-1 whitespace-pre-wrap break-words text-sm" dir="auto">{turn.text}</p>
              </div>
            ))}
          </div>
        </Panel>
      )}
    </div>
  );
}
