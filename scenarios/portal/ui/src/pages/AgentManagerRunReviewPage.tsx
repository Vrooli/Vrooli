import { useEffect, useMemo, useState } from "react";
import { Link, useLocation, useParams } from "react-router-dom";

import { getPortalAgentRun } from "../api/chat";
import { resolveApplication } from "../api/applications";
import { useChatAccess } from "../features/chat/ChatAccount";
import { isSafeAgentRunId } from "../features/chat/agentRunReviewRoute";
import { ScenarioViewerFrame } from "../features/surfaces/ScenarioViewerFrame";
import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

type PortalAgentRunRef = { chatId: string; messageId: string; runId: string };
type ReviewState = { kind: "loading" } | { kind: "unavailable" } | { kind: "ready"; src: string; title: string; ownerStatus: string };

function portalRunRef(value: unknown): PortalAgentRunRef | null {
  if (!value || typeof value !== "object") return null;
  const ref = (value as Record<string, unknown>).portalAgentRun;
  if (!ref || typeof ref !== "object") return null;
  const candidate = ref as Record<string, unknown>;
  const { chatId, messageId, runId } = candidate;
  if (typeof chatId !== "string" || !chatId.trim() || chatId.length > 200
    || typeof messageId !== "string" || !messageId.trim() || messageId.length > 200
    || typeof runId !== "string" || !isSafeAgentRunId(runId)) return null;
  return { chatId: chatId as string, messageId: messageId as string, runId: runId as string };
}

/**
 * Owner-backed, read-only route for a run whose identity came from Portal Chat.
 * It verifies the exact chat/message association with Portal/Agent Manager
 * before resolving and embedding the current Agent Manager owner surface.
 */
export function AgentManagerRunReviewPage() {
  const { runId = "" } = useParams();
  const location = useLocation();
  const access = useChatAccess();
  const { t } = useTranslation();
  const [state, setState] = useState<ReviewState>({ kind: "loading" });
  const ref = useMemo(() => portalRunRef(location.state), [location.state]);

  useEffect(() => {
    let active = true;
    setState({ kind: "loading" });
    if (!ref || !runId || ref.runId !== runId) {
      setState({ kind: "unavailable" });
      return () => { active = false; };
    }
    void (async () => {
      try {
        const verified = await getPortalAgentRun(ref.chatId, ref.messageId, access);
        if (!verified.runId || verified.runId !== runId || !verified.status) throw new Error("Portal run identity did not match owner state");
        const target = await resolveApplication("agent-manager", access?.signal, "direct", "live");
        if (target.application.scenario !== "agent-manager") throw new Error("Agent Manager catalog identity mismatch");
        const url = new URL(target.url);
        url.pathname = `/runs/${encodeURIComponent(runId)}`;
        url.searchParams.set("tab", "diff");
        if (active) setState({ kind: "ready", src: url.href, title: target.application.label || "Agent Manager", ownerStatus: verified.status });
      } catch {
        if (active) setState({ kind: "unavailable" });
      }
    })();
    return () => { active = false; };
  }, [access, ref, runId]);

  return <main data-testid={selectors.pages.agentRunReview} className="mx-auto w-full max-w-[1440px] space-y-3 p-3 sm:p-5">
    <div className="flex flex-wrap items-start justify-between gap-3">
      <div>
        <h1 className="text-xl font-semibold">{t(strings.agentRunReview.title)}</h1>
        <p className="mt-1 text-sm text-app-muted-foreground">{t(strings.agentRunReview.ownerBoundary)}</p>
      </div>
      <Link to="/chat" className="inline-flex min-h-11 items-center rounded-control border border-app-border px-3">{t(strings.studio.continueChat)}</Link>
    </div>
    {state.kind === "loading" && <p role="status">{t(strings.agentRunReview.loading)}</p>}
    {state.kind === "unavailable" && <p role="alert">{ref ? t(strings.agentRunReview.unavailable) : t(strings.agentRunReview.openFromChat)}</p>}
    {state.kind === "ready" && <section aria-label={t(strings.agentRunReview.title)} data-testid="agent-manager-run-review-owner" data-owner-status={state.ownerStatus} className="min-h-[calc(100vh-13rem)]">
      <ScenarioViewerFrame scenario="agent-manager" src={state.src} title={state.title} className="min-h-[calc(100vh-13rem)]" />
    </section>}
  </main>;
}
