import {
  MarkdownRenderer,
  type PreviewSourceContext,
} from "@vrooli/file-viewer";
import { sessionPreviewSource } from "../api/filePreview";
import { useMarkdownLinkClick } from "./messages/markdownLinks";
import { useState, useSyncExternalStore } from "react";
import { useActionQuery } from "../lib/actionQueries";
import { useQueryClient } from "@tanstack/react-query";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { FullPageDrawer } from "@vrooli/react-component-library/FullPageDrawer/1";
import {
  ArrowLeft,
  LoaderCircle,
  Ellipsis,
  SlidersHorizontal,
  Pencil,
  TriangleAlert,
  CirclePause,
  CirclePlay,
  CircleCheck,
  CircleStop,
  Target,
  GitBranch,
  Terminal,
  Check,
  ChevronRight,
  MessageSquare,
  Clock3,
  Play,
  Pause,
  Square,
} from "lucide-react";
import {
  GoalDisplayConflict,
  getGoal,
  updateGoal,
  type GoalCommand,
  type GoalMode,
  type SessionGoal,
} from "../api/sessionGoal";
import type { ComposerDraft } from "../hooks/useComposerDraft";
import { GoalPanels } from "./GoalPanels";
import "./sessionGoal.css";

const modes = { builtin: "Built-in", managed: "Managed" };
const phases = {
  running: "Running",
  paused: "Paused",
  stalled: "Stalled",
  completed: "Completed",
  stopped: "Stopped",
};
function active(goal?: SessionGoal) {
  return !!goal && goal.status !== "completed" && goal.status !== "stopped";
}
function GoalIcon({ status, busy }: { status: SessionGoal["status"]; busy: boolean }) {
  if (busy) return <LoaderCircle className="goal-progress" size={19} aria-hidden />;
  switch (status) {
    case "running":
      return <CirclePlay size={19} color="#d9ff56" />;
    case "paused":
      return <CirclePause size={19} color="#b4c6de" />;
    case "stalled":
      return <TriangleAlert size={19} color="#ffb56b" />;
    case "completed":
      return <CircleCheck size={19} color="#d9ff56" />;
    case "stopped":
      return <CircleStop size={19} />;
  }
}

type Surface =
  | "availability"
  | "details"
  | "confirm"
  | "choose"
  | "builtin"
  | "managed"
  | "guide";
export function useSessionGoal(
  id: string | null | undefined,
  draft: ComposerDraft,
  openComposer: () => void,
  openPreview?: (
    sessionId: string,
    path: string,
    source: PreviewSourceContext,
  ) => void,
  openSession?: (sessionId: string) => void,
  sessionTitle?: string,
) {
  const client = useQueryClient();
  const key = ["session-goal", id];
  const query = useActionQuery({
    meta: { operation: "sessions.goal.load" },
    queryKey: key,
    enabled: !!id,
    queryFn: ({ signal }) => getGoal(id ?? "", signal),
    retry: false,
    refetchInterval: (q) =>
      q.state.data?.progress ? 1500 : active(q.state.data?.goal) ? 5000 : 30000,
  });
  const view = query.data;
  const goal = view?.goal;
  const live = active(goal);
  const [page, setPage] = useState<
    "activity" | "objective" | "sessions" | "settings" | "more"
  >("activity");
  const [confirmedRevision, setConfirmedRevision] = useState<number>();
  const handleMarkdownLinkClick = useMarkdownLinkClick();
  function openFile(path: string, source: PreviewSourceContext) {
    if (!id || !openPreview) return;
    close();
    openPreview(id, path, source);
  }
  const markdown = (content: string) => (
    <MarkdownRenderer
      content={content}
      imageSource={id ? sessionPreviewSource(id) : undefined}
      onLinkClick={(href, event) => {
        handleMarkdownLinkClick(href, event, openFile, close);
      }}
      onFileReferenceClick={(path) => {
        openFile(path, "inline_code");
      }}
    />
  );
  const [scope, setScope] = useState(id);
  const [surface, show] = useState<Surface>();
  const [operation, setOperation] = useState("");
  const pending = !!operation;
  const progress = operation || view?.progress;
  const phase = progress || (goal && phases[goal.status]);
  const [error, setError] = useState("");
  const [picker, setPicker] = useState(false);
  if (scope !== id) {
    setPicker(false);
    setScope(id);
    show(undefined);
    setOperation("");
    setError("");
  }
  const typed = useSyncExternalStore(
    (listener) => draft.subscribe(listener),
    () => !!draft.getValue().trim(),
  );
  const choosing = surface === "choose";
  const editing =
    surface === "managed" || surface === "builtin" || surface === "guide";

  function details() {
    setPage("activity");
    show("details");
    setError("");
  }
  const options = (Object.keys(modes) as GoalMode[]).filter(
    (mode) => view?.[mode],
  );
  const available = options.length > 0;
  const needsPicker = options.length > 1;
  function choose() {
    setError("");
    if (!needsPicker) {
      show(editing ? undefined : options[0]);
      return;
    }
    setPicker(true);
  }
  function start() {
    show("choose");
    openComposer();
    choose();
  }
  function close() {
    show(undefined);
    setPicker(false);
    setError("");
  }
  async function commit(command: GoalCommand, revision = view?.revision) {
    if (
      !id ||
      !view ||
      revision === undefined ||
      draft.getSessionId() !== id ||
      pending
    )
      throw new Error("The session changed. Reopen goal details.");
    const labels: Partial<Record<GoalCommand["action"], string>> = {
      start: "Starting goal",
      resume: "Resuming goal",
      track: "Checking reply",
      guide: "Preparing follow-up",
      pause: "Pausing goal",
      stop: "Stopping goal",
    };
    setOperation(labels[command.action] ?? "Updating goal");
    setError("");
    try {
      const result = await updateGoal(id, revision, command).catch(
        (err: unknown) => {
          if (
            !(err instanceof GoalDisplayConflict) ||
            draft.getSessionId() !== id ||
            !window.confirm(
              "OpenCode reports idle and the input is empty, but the display keeps refreshing. Skip the display wait for this send only?",
            )
          )
            throw err;
          return updateGoal(id, revision, {
            ...command,
            displayConfirmation: err.confirmation,
          });
        },
      );
      await client.cancelQueries({ queryKey: key });
      client.setQueryData<typeof result>(key, (cached) =>
        cached && cached.revision > result.revision ? cached : result,
      );
    } catch (err) {
      void client.invalidateQueries({ queryKey: key });
      throw err;
    } finally {
      if (draft.getSessionId() === id) setOperation("");
    }
  }
  function act(
    action: "stop" | "pause" | "resume" | "complete" | "recover" | "track",
  ) {
    void commit({ action }, action === "stop" ? confirmedRevision : undefined)
      .then(() => {
        if (draft.getSessionId() === id && action === "stop") {
          setPage("activity");
          show((current) => (current === "confirm" ? "details" : current));
        }
      })
      .catch((err: unknown) => {
        if (draft.getSessionId() === id)
          setError(err instanceof Error ? err.message : "Goal update failed");
      });
  }
  function openGoal() {
    if (live) {
      details();
      return;
    }
    if (available && !query.isError) {
      start();
      return;
    }
    show("availability");
    if (!query.isFetching) void query.refetch();
  }
  const badge = goal ? (
    <button
      type="button"
      className="goal-badge"
      data-testid="goal-status"
      aria-label={"Goal details · " + phase}
      aria-busy={!!progress}
      title={"Goal · " + phase}
      onClick={details}
    >
      <GoalIcon status={goal.status} busy={!!progress} />
    </button>
  ) : null;

  const more = id
    ? {
        label: live
          ? "Goal details"
          : typed && available
            ? "Use draft as goal"
            : available || !goal
              ? "New goal"
              : "Goal history",
        icon:
          live && goal ? (
            <GoalIcon status={goal.status} busy={!!progress} />
          ) : (
            <Target size={16} />
          ),
        open: goal && !available ? details : openGoal,
      }
    : undefined;
  const option =
    (id && !live) || (editing && surface !== "guide") ? (
      <button
        type="button"
        disabled={pending}
        data-testid="composer-goal"
        aria-pressed={editing}
        aria-haspopup={needsPicker ? "dialog" : undefined}
        title={
          editing && !needsPicker ? "Switch back to message" : "Use as goal"
        }
        className="inline-flex min-h-11 items-center gap-1.5 rounded-lg px-3 text-xs text-wc-text-secondary hover:bg-wc-surface-input hover:text-wc-text-primary"
        onClick={available && !query.isError ? choose : openGoal}
      >
        <Target className="h-4 w-4" />
        Goal
      </button>
    ) : null;
  const task = editing
    ? {
        title:
          surface === "guide" ? "Guide and resume" : modes[surface] + " goal",
        label: surface === "guide" ? "Guide" : "Start goal",
        placeholder:
          surface === "guide"
            ? "What should change on the next turn?"
            : "Describe the outcome and how to verify it…",
        submit: (text: string) =>
          commit(
            surface === "guide"
              ? { action: "guide", message: text }
              : { action: "start", mode: surface, objective: text },
          ),
      }
    : undefined;
  const managed = goal?.mode === "managed";
  const confirming = surface === "confirm";
  const nested = confirming || page === "settings" || page === "more";
  const checks = goal?.checks ?? [];
  const reviewing = checks.some((c) => !c.verified);
  const missingReply = goal?.reason?.startsWith("No new settled reply");
  const stalled = managed && goal.status === "stalled";
  const events: Array<{
    at: string;
    action: string;
    detail: string;
    delivery: string[];
  }> = [];
  const timeline = [...(view?.recent ?? []), ...(goal?.history ?? [])];
  if (view?.recent?.length)
    timeline.sort((a, b) => Date.parse(b.at) - Date.parse(a.at));
  for (const event of timeline) {
    const prior = events.at(-1);
    if (
      prior &&
      event.action === "Confirming delivery" &&
      /^Turn [0-9]+$/.test(prior.action)
    ) {
      prior.delivery.push(event.detail);
      continue;
    }
    const parts = event.detail.split(/ (?=Context [0-9.]+%)/);
    const detail = parts.shift() ?? "";
    const receipt =
      /^(OpenCode recorded the submitted message|Sent the next step to this conversation)/.test(
        detail,
      );
    events.push({
      ...event,
      detail: receipt ? "" : detail,
      delivery: receipt ? [detail, ...parts] : parts,
    });
  }
  const day = (at?: string) =>
    at && new Date(at).toLocaleDateString(undefined, { dateStyle: "medium" });
  const today = day(new Date().toISOString());
  const tabs = ["activity", "objective", "sessions"] as const;
  const overlays = (
    <>
      <ResponsiveDialog
        testId="goal-availability"
        title="New goal"
        open={surface === "availability"}
        onClose={close}
        closeLabel="Close"
        panelClassName="wc-rcl-theme"
      >
        <div className="wc-goal methods">
          <p role="status" className="px-3 py-2">
            {query.isFetching
              ? "Checking goal availability…"
              : query.isError
                ? "Couldn’t check goals for this session. Check the connection and try again."
                : live || available
                  ? "Goals are available in this session."
                  : view?.reason ||
                    "Connect a supported coding agent to start a goal."}
          </p>
          {!query.isFetching &&
            (query.isError || (!live && !available) ? (
              <button onClick={() => void query.refetch()}>Try again</button>
            ) : (
              <button onClick={openGoal}>
                {live ? "Goal details" : "New goal"}
              </button>
            ))}
        </div>
      </ResponsiveDialog>
      <ResponsiveDialog
        testId="goal-method"
        title="How should this goal run?"
        open={picker && needsPicker}
        onClose={() => {
          setPicker(false);
        }}
        closeLabel="Close"
        avoidKeyboard
        panelClassName="wc-rcl-theme"
      >
        <div className="wc-goal methods">
          {options.map((mode) => (
            <button
              key={mode}
              disabled={live}
              aria-pressed={surface === mode}
              onClick={() => {
                show(mode);
                setPicker(false);
              }}
            >
              {mode === "managed" ? <GitBranch /> : <Terminal />}
              <span>
                <strong>{modes[mode]}</strong>
                <small>
                  {mode === "managed"
                    ? "Check results and change course if progress stalls."
                    : "Use the agent’s own goal feature in this chat."}
                </small>
              </span>
              {surface === mode ? <Check /> : <ChevronRight />}
            </button>
          ))}
          {editing && (
            <button
              onClick={() => {
                show(undefined);
                setPicker(false);
              }}
            >
              <MessageSquare />
              Switch back to message
            </button>
          )}
          {goal && !live && choosing && (
            <button
              onClick={() => {
                setPicker(false);
                details();
              }}
            >
              <Clock3 />
              Last goal details
            </button>
          )}
        </div>
      </ResponsiveDialog>
      {goal && id && (
        <FullPageDrawer
          open={surface === "details" || confirming}
          onClose={close}
          title={
            confirming
              ? "Stop goal"
              : page === "settings"
                ? "Goal settings"
                : page === "more"
                  ? "Goal actions"
                  : "Goal history"
          }
          headerLeading={
            nested ? (
              <button
                className="goal-tool"
                aria-label="Back to goal"
                onClick={details}
              >
                <ArrowLeft />
              </button>
            ) : undefined
          }
          headerActions={
            !nested && (
              <>
                {managed && (
                  <button
                    className="goal-tool"
                    aria-label="Goal settings"
                    title="Goal settings"
                    onClick={() => {
                      setPage("settings");
                    }}
                  >
                    <SlidersHorizontal />
                  </button>
                )}
                <button
                  className="goal-tool"
                  aria-label="More actions"
                  onClick={() => {
                    setPage("more");
                  }}
                >
                  <Ellipsis />
                </button>
              </>
            )
          }
          closeLabel="Close goal details"
          testId="goal-page"
          panelClassName="goal-drawer"
          avoidKeyboard
        >
          <div className="wc-goal goalpage">
            {!nested && (
              <div className="goal-top">
                <header>
                  <GoalIcon status={goal.status} busy={!!progress} />
                  <strong role="status">{phase}</strong>
                  <small>
                    {managed && "Turn " + String(goal.turns) + " · "}
                    {modes[goal.mode]}
                  </small>
                </header>
                <h3>
                  {sessionTitle &&
                  (goal.objective.trim().split("\n")[0] ?? "").length > 85
                    ? sessionTitle.replace(/^(OC|Codex|Claude)\s*\|\s*/i, "")
                    : goal.objective
                        .trim()
                        .replace(/^[# ]+/, "")
                        .replace(/[*`]/g, "")
                        .split("\n")[0]
                        ?.slice(0, 160)}
                </h3>
                <nav aria-label="Goal sections">
                  {tabs.map((tab) => (
                    <button
                      key={tab}
                      aria-pressed={page === tab}
                      onClick={() => {
                        setPage(tab);
                      }}
                    >
                      {tab.charAt(0).toUpperCase() + tab.slice(1)}
                      {tab === "sessions" &&
                        goal.links?.some(
                          (link) => link.status === "suggested",
                        ) && <span aria-label="Suggestion available"> •</span>}
                    </button>
                  ))}
                </nav>
              </div>
            )}
            <div className="scrollbody" key={confirming ? "confirm" : page}>
              {confirming ? (
                <>
                  <h3>Stop this goal?</h3>
                  <p>
                    {managed
                      ? "End automatic follow-ups. The session stays open and any current turn can finish."
                      : "Pause the built-in goal and stop tracking it here?"}
                  </p>
                </>
              ) : page === "more" ? (
                <div className="wc-goal methods">
                  <button onClick={details}>
                    <Clock3 />
                    Activity
                  </button>
                  <button
                    onClick={() => {
                      setPage("objective");
                    }}
                  >
                    <Target />
                    Objective &amp; checks
                  </button>
                  <button
                    onClick={() => {
                      setPage("sessions");
                    }}
                  >
                    <GitBranch />
                    Sessions &amp; blockers
                  </button>
                  {managed && (
                    <button
                      onClick={() => {
                        setPage("settings");
                      }}
                    >
                      <SlidersHorizontal />
                      Goal settings
                    </button>
                  )}
                  {live && (
                    <button
                      className="warn"
                      disabled={pending}
                      onClick={() => {
                        setConfirmedRevision(view.revision);
                        show("confirm");
                      }}
                    >
                      <Square />
                      Stop
                    </button>
                  )}
                </div>
              ) : page === "activity" ? (
                <>
                  {stalled && view.canTrack && !view.recent?.length && (
                    <p className="goal-receipt">
                      A newer reply is available. Resume without resending your
                      message.
                    </p>
                  )}
                  {stalled &&
                    (reviewing || (goal.turns === 1 && missingReply)) && (
                      <section className="goal-review" aria-label="Next steps">
                        {reviewing && <strong>Is the goal met?</strong>}
                        <div className="review-actions">
                          {reviewing && (
                            <button
                              className="review-complete"
                              disabled={pending}
                              onClick={() => {
                                act("complete");
                              }}
                            >
                              <Check /> Mark complete
                            </button>
                          )}
                          {goal.turns === 1 && missingReply && (
                            <button
                              className="review-complete"
                              disabled={pending}
                              onClick={() => {
                                act("recover");
                              }}
                            >
                              Reconnect OpenCode and continue
                            </button>
                          )}
                        </div>
                      </section>
                    )}

                  {goal.reason &&
                    goal.reason !== goal.history?.[0]?.detail &&
                    markdown(goal.reason)}
                  {!events.length && <p>No activity reported yet.</p>}
                  {events.map((event, i) => {
                    const date = day(event.at);
                    const first = date !== day(events[i - 1]?.at);
                    const last = date !== day(events[i + 1]?.at);
                    return (
                      <div key={event.at + event.action}>
                        {first && <h4>{date === today ? "Today" : date}</h4>}
                        <div
                          className="wc-timeline-row goal-event"
                          data-timeline-first={first || undefined}
                          data-last={last}
                          data-alert={/stalled|needs review/i.test(
                            event.action,
                          )}
                          data-timeline-kind={
                            /guid|paus|resum|start|updated/i.test(event.action)
                              ? "user"
                              : "assistant"
                          }
                        >
                          <header>
                            <strong>{event.action}</strong>
                            <time
                              dateTime={event.at}
                              title={new Date(event.at).toLocaleString()}
                            >
                              {new Date(event.at).toLocaleTimeString([], {
                                hour: "2-digit",
                                minute: "2-digit",
                              })}
                            </time>
                          </header>
                          {event.detail &&
                            (view.recent?.some((e) => e.at === event.at) ? (
                              <p className="goal-receipt">{event.detail}</p>
                            ) : (
                              markdown(event.detail)
                            ))}
                          {event.delivery.length > 0 && (
                            <details className="goal-delivery">
                              <summary>
                                {event.detail ? "Usage" : "Delivery details"}
                              </summary>
                              {event.delivery.map((text, index) => (
                                <div key={index}>{text}</div>
                              ))}
                            </details>
                          )}
                        </div>
                      </div>
                    );
                  })}
                </>
              ) : (
                <>
                  <GoalPanels
                    page={page}
                    goal={goal}
                    view={view}
                    sessionId={id}
                    revision={view.revision}
                    pending={pending}
                    markdown={markdown}
                    commit={commit}
                    onBack={details}
                    onRules={() => {
                      setPage("sessions");
                    }}
                    openSession={(target) => {
                      close();
                      openSession?.(target);
                    }}
                  />
                  {page === "objective" && (
                    <>
                      {checks.length ? (
                        <>
                          <div className="bars">
                            {checks.map((check, index) => (
                              <i key={index} data-verified={check.verified} />
                            ))}
                          </div>
                          <h4>
                            Verified outcomes{" "}
                            <small>
                              {checks.filter((c) => c.verified).length} of{" "}
                              {checks.length}
                            </small>
                          </h4>
                          {checks.map(({ label, detail, verified }, index) => (
                            <details key={index} className="proof">
                              <summary>
                                {verified ? (
                                  <Check aria-label="Verified" />
                                ) : (
                                  <Clock3
                                    aria-label="Unverified"
                                    color="#ffbf78"
                                  />
                                )}
                                {markdown(label)}
                                <ChevronRight />
                              </summary>
                              {markdown(detail)}
                            </details>
                          ))}
                        </>
                      ) : null}
                    </>
                  )}
                </>
              )}
            </div>
            {error && <p role="alert">{error}</p>}
            {query.isError && (
              <p role="alert">Goal status could not be refreshed.</p>
            )}
            {live && (page === "activity" || confirming) && (
              <div className="actions">
                {confirming ? (
                  <>
                    <button disabled={pending} onClick={details}>
                      Cancel
                    </button>
                    <button
                      className="warn"
                      disabled={pending}
                      onClick={() => {
                        act("stop");
                      }}
                    >
                      <Square />
                      Stop goal
                    </button>
                  </>
                ) : (
                  <>
                    {managed && (
                      <button
                        disabled={pending}
                        onClick={() => {
                          show("guide");
                          openComposer();
                        }}
                      >
                        <Pencil />
                        Guide
                      </button>
                    )}
                    {stalled ? (
                      <button
                        className="primary"
                        disabled={pending}
                        onClick={() => {
                          if (view.canTrack) {
                            act("track");
                            return;
                          }
                          void commit({
                            action: "guide",
                            message:
                              "The goal is not complete. Check the full objective against the work already done. Continue implementing and verifying the remaining work, including any remaining direction you identified. Preserve completed work. A major slice alone is partial progress.",
                          }).catch((err: unknown) => {
                            if (draft.getSessionId() === id)
                              setError(
                                err instanceof Error
                                  ? err.message
                                  : "Goal update failed",
                              );
                          });
                        }}
                      >
                        <Play />{" "}
                        {view.canTrack
                          ? "Resume from reply"
                          : reviewing
                            ? "Keep working"
                            : "Continue"}
                      </button>
                    ) : (
                      <button
                        className="primary"
                        disabled={pending}
                        onClick={() => {
                          act(goal.status === "running" ? "pause" : "resume");
                        }}
                      >
                        {goal.status === "running" ? (
                          <>
                            <Pause />
                            Pause
                          </>
                        ) : (
                          <>
                            <Play />
                            Resume
                          </>
                        )}
                      </button>
                    )}
                  </>
                )}
              </div>
            )}
          </div>
        </FullPageDrawer>
      )}
    </>
  );
  return { badge, more, option, task, overlays, close };
}
