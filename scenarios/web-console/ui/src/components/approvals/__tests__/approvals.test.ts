import { ConversationApprovals } from "../ConversationApprovals";
import { fetchScenarioLink } from "../../../api/notifications";
vi.mock("../../../api/notifications", () => ({ fetchScenarioLink: vi.fn() }));
import { afterEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createElement } from "react";
import type { ApprovalDecision } from "../../../api/approvals";
import { parseApprovalsDeepLink, useApprovalsStore } from "../../../stores/useApprovalsStore";
import {
  approveOptionKey,
  currentChoice,
  isActionable,
  recommendedOption,
  relativeTime,
  safeContextUrl,
  secondaryOptions,
  sortDecisions,
  urgencyRank,
} from "../approvalsFormat";
import ApprovalContextPanel from "../ApprovalContextPanel";
import { renderWithProviders } from "../../../test-utils";
import { setLocale } from "../../../i18n";
import ApprovalsDrawer from "../ApprovalsDrawer";
import { useApprovals } from "../../../hooks/useApprovals";
import { answerApproval, getApproval } from "../../../api/approvals";
import { APIError } from "../../../lib/errors";
import { useWorkspaceStore, type PaneMetadata } from "../../../stores/useWorkspaceStore";
import { useSessionActivityStore } from "../../../stores/useSessionActivityStore";
import { useConversationStore } from "../../../stores/useConversationStore";
import { useAuthStore } from "../../../stores/authStore";

vi.mock("../../../hooks/useApprovals", () => ({ useApprovals: vi.fn() }));
vi.mock("../../../api/approvals", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../../api/approvals")>();
  return { ...actual, answerApproval: vi.fn(), getApproval: vi.fn() };
});
const mobile = vi.hoisted(() => vi.fn(() => false));
vi.mock("@vrooli/react-component-library/useMediaQuery/1", () => ({ useMediaQuery: mobile, useBreakpoint: () => true }));
afterEach(() => {
  useApprovalsStore.getState().setDecisions([]);
  mobile.mockReset();
  vi.clearAllMocks();
  useApprovalsStore.setState({ pendingDeepLinkId: null, shouldOpenDrawer: false });
  useWorkspaceStore.setState({ panes: [], groups: [] });
  useSessionActivityStore.setState({ activities: {} });
  useConversationStore.setState({ sessions: {} });
  useAuthStore.setState({ error: null });
});

function decision(over: Partial<ApprovalDecision>): ApprovalDecision {
  return {
    id: "a",
    question: "q",
    options: [
      { key: "yes", label: "Yes" },
      { key: "no", label: "No" },
    ],
    recommended: "yes",
    recommendationReason: "",
    defaultAnswer: "",
    reversible: true,
    urgency: "normal",
    contextUrl: "",
    bigPicture: "",
    technicalDetails: "",
    deadline: "",
    state: "pending",
    answer: "",
    answerLabel: "",
    note: "",
    answeredBy: "",
    answeredAt: "",
    late: false,
    defaultAppliedAt: "",
    resolvedAt: "",
    createdAt: new Date().toISOString(),
    updatedAt: "",
    source: "agent-manager",
    sourceEventType: "agent-manager.run-review.decision_requested.v1",
    kind: "run-review",
    ...over,
  };
}

describe("approvalsFormat", () => {
  it("ranks urgency highest-first", () => {
    expect(urgencyRank("critical")).toBeGreaterThan(urgencyRank("high"));
    expect(urgencyRank("high")).toBeGreaterThan(urgencyRank("normal"));
    expect(urgencyRank("")).toBe(0);
  });

  it("sorts by urgency then soonest deadline", () => {
    const now = Date.now();
    const low = decision({ id: "low", urgency: "low" });
    const crit = decision({ id: "crit", urgency: "critical" });
    const highSoon = decision({ id: "soon", urgency: "high", deadline: new Date(now + 60_000).toISOString() });
    const highLate = decision({ id: "late", urgency: "high", deadline: new Date(now + 600_000).toISOString() });
    const order = sortDecisions([low, highLate, crit, highSoon]).map((d) => d.id);
    expect(order).toEqual(["crit", "soon", "late", "low"]);
  });

  it("resolves the recommended option and the rest", () => {
    const d = decision({});
    expect(recommendedOption(d)).toEqual({ key: "yes", label: "Yes" });
    expect(secondaryOptions(d).map((o) => o.key)).toEqual(["no"]);
  });

  it("marks only a pending decision actionable", () => {
    expect(isActionable(decision({ state: "pending" }))).toBe(true);
    expect(isActionable(decision({ state: "expired" }))).toBe(false);
    expect(isActionable(decision({ state: "answered" }))).toBe(false);
  });

  it("formats relative time for past and future", () => {
    const now = Date.now();
    expect(relativeTime(new Date(now + 2 * 3600_000).toISOString(), now)).toBe("in 2h");
    expect(relativeTime(new Date(now - 6 * 60_000).toISOString(), now)).toBe("6m ago");
    expect(relativeTime("", now)).toBe("");
  });

  it("approveOptionKey returns the recommended option only when valid", () => {
    expect(approveOptionKey(decision({ recommended: "yes" }))).toBe("yes");
    // An invalid recommendation must NOT fall back to options[0] for approve.
    expect(approveOptionKey(decision({ recommended: "nonexistent" }))).toBeNull();
    expect(approveOptionKey(decision({ recommended: "" }))).toBeNull();
  });
});

describe("safeContextUrl", () => {
  it("allows http(s) and root-relative URLs", () => {
    expect(safeContextUrl("https://vrooli.com/x")).toBe("https://vrooli.com/x");
    expect(safeContextUrl("http://localhost:8080/y")).toBe("http://localhost:8080/y");
    expect(safeContextUrl("/scenarios/deployment-manager/release/1")).toBe("/scenarios/deployment-manager/release/1");
  });

  it("rejects dangerous or protocol-relative schemes (XSS guard)", () => {
    expect(safeContextUrl("javascript:alert(1)")).toBeNull();
    expect(safeContextUrl("JavaScript:alert(1)")).toBeNull();
    expect(safeContextUrl("data:text/html,<script>alert(1)</script>")).toBeNull();
    expect(safeContextUrl("vbscript:msgbox(1)")).toBeNull();
    expect(safeContextUrl("//evil.com/x")).toBeNull();
    expect(safeContextUrl("")).toBeNull();
    expect(safeContextUrl("   ")).toBeNull();
    expect(safeContextUrl("not a url")).toBeNull();
  });
});

describe("ApprovalContextPanel", () => {
  it("shows producer evidence before the technical metadata disclosure", async () => {
    await setLocale("en");
    renderWithProviders(
      createElement(ApprovalContextPanel, {
        decision: decision({
          bigPicture: "Protect the deployment window.",
          technicalDetails: "The image digest changed.",
        }),
        contextUrl: "",
      }),
    );

    expect(screen.getByText("The image digest changed.")).toBeVisible();
    expect(screen.getByText("Event")).not.toBeVisible();
    expect(screen.getByText("Technical details")).toBeInTheDocument();
  });

  it("hands a technical-details file link to the workspace preview", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    const onOpenFilePreview = vi.fn();
    renderWithProviders(
      createElement(ApprovalContextPanel, {
        decision: decision({ technicalDetails: "Read [the packet](/home/operator/work/BRIEF.md)." }),
        contextUrl: "",
        onOpenFilePreview,
      }),
    );

    await user.click(screen.getByRole("link", { name: "the packet" }));

    expect(onOpenFilePreview).toHaveBeenCalledWith("/home/operator/work/BRIEF.md", "message_link");
  });
});

describe("ApprovalsDrawer context interactions", () => {
  it("shows a waiting session beside approvals and opens it from its explanation", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    const onActivateSession = vi.fn();
    const waitingPane: PaneMetadata = {
      sessionId: "blocked-session",
      name: "Blocked build",
      headerColor: "transparent",
      themeId: "default",
      fontSize: 14,
      groupId: null,
      supportsMessagesView: true,
      manuallyUnread: false,
    };
    useWorkspaceStore.setState({ panes: [
      { ...waitingPane, sessionId: "unread-session", name: "Unread build", manuallyUnread: true },
      waitingPane,
      ...Array.from({ length: 12 }, (_, index) => ({
        ...waitingPane, sessionId: `later-${index}`, name: `Work ${index}`, manuallyUnread: true,
      })),
    ], groups: [] });
    useSessionActivityStore.setState({ activities: { "blocked-session": {
      state: "waiting",
      source: "hook",
      confidence: 0.9,
      since: "2026-12-08T12:00:00Z",
      harness: "test-harness",
      prompt: { kind: "question", text: "Choose the package version", options: [], answerable: true },
    } } });
    useConversationStore.setState({ sessions: {} });
    vi.mocked(useApprovals).mockReturnValue({
      data: [decision({ id: "approval-1", question: "Approve release?" })],
      isLoading: false,
      error: null,
      refetch: vi.fn(),
    } as never);

    const onClose = vi.fn();
    const view = renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose, onActivateSession }));

    const row = await screen.findByTestId("attention-session-row-blocked-session");
    expect(within(row).getByText("Needs you")).toBeVisible();
    expect(row).toHaveTextContent("Needs you");
    const approval = screen.getByTestId("approval-row-approval-1");
    expect(approval).toHaveTextContent("Pending");
    const unread = screen.getByTestId("attention-session-row-unread-session");
    expect(row.compareDocumentPosition(approval) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    expect(approval.compareDocumentPosition(unread) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
    const getQueueViewport = () => {
      const viewport = screen.getByTestId("approvals-list")
        .querySelector<HTMLElement>("[data-rcl-virtual-list-viewport]");
      if (!viewport) throw new Error("Attention queue viewport is missing");
      return viewport;
    };
    const viewport = getQueueViewport();
    viewport.scrollTop = 140;
    fireEvent.scroll(viewport);
    await user.click(row);
    const detail = await screen.findByTestId("attention-session-detail");
    expect(screen.getByTestId("approvals-list")).toContainElement(row);
    expect(screen.getByTestId("approvals-detail")).toContainElement(detail);
    expect(within(detail).getByRole("heading", { name: "Choose the package version" })).toBeInTheDocument();
    expect(within(detail).getByText(/hook · test-harness/)).not.toBeVisible();
    await user.click(within(detail).getByText("Technical details"));
    expect(within(detail).getByText(/hook · test-harness/)).toBeVisible();
    await user.click(within(detail).getByRole("button", { name: "Review prompt" }));
    expect(onActivateSession).toHaveBeenCalledWith("blocked-session", "prompt");
    expect(onClose).toHaveBeenCalledOnce();
    view.rerender(createElement(ApprovalsDrawer, { open: false, onClose, onActivateSession }));
    await waitFor(() => { expect(screen.queryByTestId("approvals-list")).not.toBeInTheDocument(); });
    view.rerender(createElement(ApprovalsDrawer, { open: true, onClose, onActivateSession }));
    await waitFor(() => { expect(getQueueViewport().scrollTop).toBe(140); });
  });

  it("selects a routed sidebar item and reports row selection in the embedded attention page", async () => {
    await setLocale("en");
    const first = decision({ id: "first", question: "Approve the first plan?" });
    const second = decision({ id: "second", question: "Approve the second plan?" });
    vi.mocked(useApprovals).mockReturnValue({ data: [first, second], isLoading: false, error: null, refetch: vi.fn() } as never);
    const onSelectItem = vi.fn();
    renderWithProviders(createElement(ApprovalsDrawer, {
      open: true,
      embedded: true,
      onClose: vi.fn(),
      selectedItemId: "approval:second",
      onSelectItem,
    }), { route: "/attention" });

    expect(await screen.findByTestId("attention-page")).toBeInTheDocument();
    expect(screen.getByTestId("approvals-detail")).toHaveTextContent("Approve the second plan?");
    fireEvent.click(screen.getByTestId("approval-row-first"));
    expect(onSelectItem).toHaveBeenCalledWith("approval:first");
  });

  it("previews and searches the first unread reply without acknowledging it, then follows the live cursor", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    const onActivateSession = vi.fn();
    const sessionId = "reader";
    useWorkspaceStore.setState({ panes: [{
      sessionId, name: "Release notes", groupId: null, supportsMessagesView: true,
    } as PaneMetadata] });
    vi.mocked(useApprovals).mockReturnValue({ data: [], isLoading: false, error: null } as never);
    const store = useConversationStore.getState();
    const reply = (sequence: number, text: string) => ({
      id: "reply-" + sequence, sessionId, sequence, text, source: "claude_hook", role: "assistant",
      speechParagraphs: [], summarized: false, createdAt: "now", deliveryState: "received", ttsState: "idle", consumptionState: "seen",
    } as const);
    const first = { ...reply(1, "Installer ready"), speechParagraphs: [] };
    const second = { ...reply(2, "Manifest checked"), speechParagraphs: [] };
    const cursor = { lastSeenSequence: 0, lastListenedSequence: 0 };
    store.hydrateSession(sessionId, [second], cursor, {
      oldestSequence: 2, hasOlder: true, totalCount: 2,
      unreadReplies: { count: 2, firstSequence: 1, firstEventId: first.id, throughSequence: 2 },
    });
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn(), onActivateSession }));
    const row = await screen.findByTestId("attention-session-row-reader");
    expect(row).toHaveTextContent("2 unread replies");
    expect(row).not.toHaveTextContent(second.text);
    await act(async () => { store.prependEvents(sessionId, [first], { oldestSequence: 1, hasOlder: false, totalCount: 2 }); });
    expect(row).toHaveTextContent(first.text);
    const inspector = screen.getByTestId("approvals-detail");
    expect(within(inspector).getByText(first.text)).toBeVisible();
    expect(useConversationStore.getState().sessions.reader?.cursor.lastSeenSequence).toBe(0);
    const search = screen.getByPlaceholderText("Search attention…");
    await user.type(search, "Installer");
    expect(screen.getByTestId("attention-session-row-reader")).toBeVisible();
    await user.clear(search);
    act(() => store.updateCursor(sessionId, { lastSeenSequence: 1 }));
    expect(await within(inspector).findByText(second.text)).toBeVisible();
    await user.click(within(inspector).getByRole("button", { name: "Open Messages" }));
    expect(onActivateSession).toHaveBeenCalledWith(sessionId);
  });

  it("limits Needs you to pending decisions and prompts, then leaves a resolved session inspector", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    useWorkspaceStore.setState({ panes: [
      { sessionId: "wait", name: "Release", groupId: null } as PaneMetadata,
      { sessionId: "read", name: "Notes", groupId: null, manuallyUnread: true } as PaneMetadata,
    ] });
    useSessionActivityStore.setState({ activities: { wait: {
      state: "waiting", source: "hook", confidence: 1, since: "now", harness: "codex",
    } } });
    vi.mocked(useApprovals).mockReturnValue({
      data: [decision({ id: "ready", question: "Approve release?" })], isLoading: false, error: null,
    } as never);
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));
    await user.selectOptions(screen.getByRole("combobox", { name: "Filter by status" }), "needs-you");
    expect(screen.queryByTestId("attention-session-row-read")).toBeNull();
    expect(screen.getByTestId("attention-session-row-wait")).toBeVisible();
    expect(screen.getByTestId("approval-row-ready")).toBeVisible();
    expect(screen.getByTestId("attention-session-detail")).toBeVisible();
    act(() => useSessionActivityStore.setState({ activities: {} }));
    expect(await within(screen.getByTestId("approvals-detail")).findByText("Approve release?")).toBeVisible();
  });

  it("does not auto-select passive unread activity while pending approvals load", async () => {
    await setLocale("en");
    useWorkspaceStore.setState({ panes: [{
      sessionId: "unread-session", name: "Unread build", manuallyUnread: true, groupId: null,
    } as PaneMetadata] });
    vi.mocked(useApprovals).mockReturnValue({ data: undefined, isLoading: true, error: null } as never);

    const drawer = createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() });
    const view = renderWithProviders(drawer);
    expect(await screen.findByTestId("attention-session-row-unread-session")).toBeInTheDocument();
    expect(screen.queryByTestId("attention-session-detail")).not.toBeInTheDocument();

    vi.mocked(useApprovals).mockReturnValue({
      data: [decision({ id: "approval-1", question: "Approve release?" })],
      isLoading: false, error: null,
    } as never);
    view.rerender(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));
    expect(await within(screen.getByTestId("approvals-detail")).findByText("Approve release?")).toBeVisible();
  });

  it("uses one attention scope at a time and searches within it", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    vi.mocked(useApprovals).mockReturnValue({
      data: [
        decision({ id: "release", question: "Review release?" }),
        decision({ id: "restore", question: "Restore confirmed", state: "answered" }),
        decision({ id: "backup", question: "Backup confirmed", state: "answered" }),
      ],
      isLoading: false,
      error: null,
    } as never);
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));

    const scope = screen.getByRole("combobox", { name: "Filter by status" });
    const list = within(screen.getByTestId("approvals-list"));
    expect(scope).toHaveValue("pending");
    expect(screen.getByTestId("approvals-list").querySelector("[data-rcl-virtual-list-viewport]")).toBeNull();
    await waitFor(() => { expect(screen.getByRole("searchbox")).toHaveFocus(); });
    expect(list.getByTestId("approval-row-release")).toBeVisible();
    expect(list.queryByTestId("approval-row-restore")).not.toBeInTheDocument();

    await user.selectOptions(scope, "resolved");
    expect(scope).toHaveValue("resolved");
    expect(list.queryByTestId("approval-row-release")).not.toBeInTheDocument();
    expect(list.getByTestId("approval-row-restore")).toBeVisible();
    expect(list.getByTestId("approval-row-backup")).toBeVisible();

    await user.click(list.getByTestId("approval-row-restore"));
    await user.type(screen.getByRole("searchbox"), "restore");
    expect(list.getByTestId("approval-row-restore")).toBeVisible();
    expect(list.queryByTestId("approval-row-backup")).not.toBeInTheDocument();
  });

  it("renders safe links in the actual approval question detail", async () => {
    await setLocale("en");
    vi.mocked(useApprovals).mockReturnValue({
      data: [decision({ question: "Review [the run](https://example.com/run) or [unsafe](javascript:alert(1))." })],
      isLoading: false,
      error: null,
      refetch: vi.fn(),
    } as never);

    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));

    const link = await screen.findByRole("link", { name: "the run" });
    expect(link).toHaveAttribute("href", "https://example.com/run");
    expect(link).toHaveAttribute("target", "_blank");
    expect(screen.queryByRole("link", { name: "unsafe" })).not.toBeInTheDocument();
  });

  it.each([false, true])("rechecks a direct decision outside the inbox before sending (revised=%s)", async (revised) => {
    await setLocale("en");
    const user = userEvent.setup();
    const ask = decision({ id: "direct", revision: 1, reversible: true });
    vi.mocked(useApprovals).mockReturnValue({ data: [], isLoading: false, error: null, refetch: vi.fn() } as never);
    vi.mocked(getApproval).mockClear().mockResolvedValueOnce(ask).mockResolvedValueOnce({ ...ask, revision: revised ? 2 : 1 });
    vi.mocked(answerApproval).mockClear().mockResolvedValue(undefined);
    useApprovalsStore.getState().requestOpen(ask.id);
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));
    await user.click(await screen.findByTestId("approvals-answer-recommended"));
    expect(getApproval).toHaveBeenCalledTimes(2);
    if (revised) expect(await screen.findByText(/choice is no longer current/)).toBeVisible();
    expect(answerApproval).toHaveBeenCalledTimes(revised ? 0 : 1);
  });

  it("opens the full Hub packet using the operator route and keeps the text brief", async () => {
    await setLocale("en");
    vi.mocked(fetchScenarioLink).mockResolvedValue("https://hub.example.com/proxy/");
    const ask = decision({ id: "abc/1", hasExplainer: true, question: "Review the deployment?" });
    vi.mocked(useApprovals).mockReturnValue({ data: [ask], isLoading: false, error: null, refetch: vi.fn() } as never);
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));
    expect(await screen.findByRole("link", { name: /Review full decision/ })).toHaveAttribute("href", "https://hub.example.com/proxy/asks/abc%2F1");
    expect(screen.getByTestId("approval-question")).toHaveTextContent(ask.question);
  });

  it("only promotes the current Hub frame and keeps its draft mounted across view changes", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    const origin = "https://hub.example.com";
    vi.mocked(fetchScenarioLink).mockResolvedValue(origin);
    const ask = decision({ id: "packet", revision: 3, hasExplainer: true });
    vi.mocked(useApprovals).mockReturnValue({ data: [ask], isLoading: false, error: null, refetch: vi.fn() } as never);
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));
    const frame = await screen.findByTitle("Interactive decision") as HTMLIFrameElement;
    expect(frame.src).toBe(origin + "/embedded/asks/packet?revision=3");
    const source = frame.contentWindow!;
    const post = vi.spyOn(source, "postMessage");
    const signal = (type: string, revision = 3, sender = source, from = origin) => {
      fireEvent(window, new MessageEvent("message", { origin: from, source: sender, data: { type, revision, askId: ask.id } }));
    };
    signal("hub.packet.connect");
    expect(post).toHaveBeenCalledWith({ type: "console.packet.mount", askId: ask.id, revision: 3, locale: "en" }, origin);
    signal("hub.packet.ready", 2);
    signal("hub.packet.ready", 3, window);
    signal("hub.packet.ready", 3, source, "https://other.example.com");
    expect(frame).not.toBeVisible();
    signal("hub.packet.ready");
    expect(frame).toBeVisible();
    expect(screen.queryByTestId("approvals-answer-recommended")).toBeNull();
    await user.click(screen.getByRole("button", { name: "Text view" }));
    expect(frame).not.toBeVisible();
    expect(screen.getByTestId("approval-question")).toBeVisible();
    await user.click(screen.getByRole("button", { name: "Interactive decision" }));
    expect(frame.contentWindow).toBe(source);
    expect(frame).toBeVisible();
  });

  it.each(["older", "newer"])("keeps the newest link when a late response arrives for %s", async (firstId) => {
    await setLocale("en");
    const user = userEvent.setup();
    const latest = decision({ id: "newer", question: "Approve new plan?", revision: 2 });
    let finish!: (row: ApprovalDecision) => void;
    const pending = new Promise<ApprovalDecision>((resolve) => { finish = resolve; });
    vi.mocked(useApprovals).mockReturnValue({ data: [], isLoading: false, error: null, refetch: vi.fn() } as never);
    vi.mocked(getApproval).mockReturnValueOnce(pending).mockResolvedValueOnce(latest).mockResolvedValueOnce(latest);
    vi.mocked(answerApproval).mockResolvedValueOnce(undefined);
    useApprovalsStore.getState().requestOpen(firstId);
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));
    act(() => useApprovalsStore.getState().requestOpen(latest.id));
    const detail = within(screen.getByTestId("approvals-detail"));
    expect(await detail.findByText(latest.question)).toBeVisible();
    await user.type(detail.getByTestId("approvals-note"), "Reviewed");
    await act(async () => {
      finish(decision({ id: firstId, question: "Old plan?", revision: 1 }));
      await pending;
    });
    expect(detail.getByText(latest.question)).toBeVisible();
    await user.click(detail.getByTestId("approvals-answer-recommended"));
    expect(answerApproval).toHaveBeenCalledWith("newer", "yes", "Reviewed", 2);
  });

  it("returns from a missing mobile link to the pending list", async () => {
    await setLocale("en");
    mobile.mockReturnValue(true);
    vi.mocked(useApprovals).mockReturnValue({ data: [decision({ id: "next" })], isLoading: false, error: null } as never);
    vi.mocked(getApproval).mockRejectedValueOnce(new APIError(404, { code: "not_found", message: "Missing", category: "validation" }));
    useApprovalsStore.getState().requestOpen("gone");
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));
    expect(await screen.findByText("This decision is no longer available.")).toBeVisible();
    expect(screen.queryByTestId("approvals-answer-recommended")).toBeNull();
    await userEvent.setup().click(screen.getByRole("button", { name: "View all" }));
    expect(screen.getByRole("searchbox")).toBeVisible();
    expect(screen.getByTestId("approval-row-next")).toBeVisible();
  });

  it.each([false, true])("loads a linked decision outside the pending list (retry=%s)", async (retry) => {
    await setLocale("en");
    const resolved = decision({ id: "history", question: "Previously decided?", state: "answered", answer: "yes", answerLabel: "Yes" });
    vi.mocked(useApprovals).mockReturnValue({ data: [], isLoading: false, error: null, refetch: vi.fn() } as never);
    if (retry) vi.mocked(getApproval).mockRejectedValueOnce(new Error("Temporary outage"));
    vi.mocked(getApproval).mockResolvedValueOnce(resolved);
    useApprovalsStore.getState().requestOpen("history");
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));
    if (retry) {
      await userEvent.setup().click(await screen.findByRole("button", { name: "Retry" }));
    }
    expect(await within(screen.getByTestId("approvals-detail")).findByText("Previously decided?")).toBeInTheDocument();
    expect(screen.getByTestId("approvals-resolved-note")).toBeInTheDocument();
    expect(screen.queryByTestId("approvals-answer-recommended")).not.toBeInTheDocument();
    expect(getApproval).toHaveBeenCalledWith("history");
    expect(getApproval).toHaveBeenCalledTimes(retry ? 2 : 1);
  });

  it("offers a retry when the approvals service is unavailable", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    const refetch = vi.fn();
    vi.mocked(useApprovals).mockReturnValue({
      data: [], isLoading: false,
      error: new APIError(503, { code: "notifications_unavailable", message: "Approvals service is unavailable", category: "dependency" }),
      failureInfo: { retry: true },
      refetch,
    } as never);
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));
    const unavailable = screen.getByTestId("approvals-unavailable");
    await user.click(within(unavailable).getByRole("button"));
    expect(refetch).toHaveBeenCalledTimes(1);
  });

  it("hides stale answer controls when the session expires", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    vi.mocked(useApprovals).mockReturnValue({ data: [decision({})], isLoading: false, error: null, refetch: vi.fn() } as never);
    vi.mocked(answerApproval).mockRejectedValue(new APIError(401, { code: "unauthorized", message: "Your session expired", category: "authorization" }));
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));
    await user.click(await screen.findByTestId("approvals-answer-recommended"));
    expect(await screen.findByTestId("approvals-session-expired")).toBeInTheDocument();
    expect(screen.queryByTestId("approvals-answer-recommended")).not.toBeInTheDocument();
  });

  it("shows the sign-in failure reference in the session-expired state", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    const signIn = useAuthStore.getState().signIn;
    const error = {
      message: "Identity provider is unavailable",
      code: "oauth_unavailable",
      category: "dependency" as const,
      requestId: "request-auth-approval-3",
    };
    useAuthStore.setState({
      signIn: () => {
        useAuthStore.setState({ error });
        return Promise.resolve(error);
      },
    });
    vi.mocked(useApprovals).mockReturnValue({ data: [decision({})], isLoading: false, error: null, refetch: vi.fn() } as never);
    vi.mocked(answerApproval).mockRejectedValue(new APIError(401, { code: "unauthorized", message: "Your session expired", category: "authorization" }));
    try {
      renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));
      await user.click(await screen.findByTestId("approvals-answer-recommended"));
      await user.click(await screen.findByRole("button", { name: "Sign in" }));

      expect(await screen.findByTestId("create-error-banner")).toHaveTextContent("Identity provider is unavailable");
      expect(screen.getByTestId("create-error-banner")).toHaveTextContent("request-auth-approval-3");
    } finally {
      useAuthStore.setState({ signIn, error: null });
    }
  });

  it.each(["answered", "resolved elsewhere"])("does not leave a stale actionable detail after %s", async (outcome) => {
    await setLocale("en");
    const user = userEvent.setup();
    const refetch = vi.fn().mockResolvedValue({});
    vi.mocked(useApprovals).mockReturnValue({ data: [decision({ question: "Approve the release?" })], isLoading: false, error: null, refetch } as never);
    vi.mocked(answerApproval).mockReset();
    if (outcome === "answered") vi.mocked(answerApproval).mockResolvedValue(undefined);
    else vi.mocked(answerApproval).mockRejectedValue(new APIError(409, { code: "approval_already_resolved", message: "This decision was already resolved", category: "validation" }));
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));

    await user.click(await screen.findByTestId("approvals-answer-recommended"));
    await waitFor(() => { expect(refetch).toHaveBeenCalled(); });
    expect(screen.queryByTestId("approvals-answer-recommended")).not.toBeInTheDocument();
    if (outcome === "resolved elsewhere") expect(screen.getByTestId("approvals-already-resolved")).toBeInTheDocument();
  });

  it("finds decisions by the project or a quiet originating pane without exposing session IDs", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    useWorkspaceStore.setState({
      panes: [{ sessionId: "private-session", name: "Quiet pane", groupId: "g", supportsMessagesView: true,
        manuallyUnread: false, headerColor: "", themeId: "default", fontSize: 14 }],
      groups: [{ id: "g", name: "Desktop", color: "", isCollapsed: true }],
    });
    vi.mocked(useApprovals).mockReturnValue({
      data: [
        decision({ id: "linked", createdAt: "2026-01-03T00:00:00Z", webConsoleSessionId: "private-session" }),
        decision({ id: "named", createdAt: "2026-01-01T00:00:00Z", webConsoleSessionId: "private-session", projectName: "Mobile" }),
        decision({ id: "related", createdAt: "2026-01-02T00:00:00Z", projectName: "Desktop" }),
      ], isLoading: false, error: null,
    } as never);
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));
    const list = within(screen.getByTestId("approvals-list"));
    expect(list.getAllByTestId(/^approval-row-/).map(row => row.dataset.testid)).toEqual([
      "approval-row-linked", "approval-row-related", "approval-row-named",
    ]);
    expect(list.getByRole("heading", { name: /^Desktop/ })).toBeVisible();
    expect(list.getByTestId("approval-row-linked")).toHaveTextContent("Agent Manager");
    expect(list.getByTestId("approval-row-linked")).not.toHaveTextContent("Pending");
    expect(list.getByRole("heading", { name: /^Mobile/ })).toBeVisible();
    expect(list.getByTestId("approval-row-named")).toHaveTextContent("Agent Manager");
    expect(list.queryByText(/private-session/)).toBeNull();
    const search = screen.getByRole("searchbox");
    await user.type(search, "desktop");
    expect(list.queryByTestId("approval-row-named")).toBeNull();
    expect(list.getByTestId("approval-row-linked")).toBeVisible();
    await user.clear(search);
    await user.type(search, "mobile");
    expect(list.getByTestId("approval-row-named")).toBeVisible();
    expect(list.queryByTestId("approval-row-linked")).toBeNull();
  });

  it("uses an authored heading, preserves the complete question and searches both", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    const title = "Remove old builds";
    const question = "Delete the 43 archived builds from staging and lose their logs permanently?";
    vi.mocked(useApprovals).mockReturnValue({
      data: [decision({ title, question, bigPicture: title, reversible: false })], isLoading: false, error: null,
    } as never);
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));
    const detail = within(await screen.findByTestId("approvals-detail"));
    expect(await detail.findByRole("heading", { name: title })).toBeVisible();
    expect(detail.getAllByText(title)).toHaveLength(1);
    const row = within(screen.getByTestId("approval-row-a"));
    expect(row.getByText(question)).toBeVisible();
    expect(row.getByText("Not reversible")).toBeVisible();
    expect(detail.getByTestId("approval-question")).toHaveTextContent(question);
    const search = screen.getByRole("searchbox");
    for (const term of ["old builds", "staging", "agent-manager", "Agent Manager"]) {
      await user.clear(search);
      await user.type(search, term);
      expect(screen.getByTestId("approval-row-a")).toHaveTextContent(title);
    }
  });

  it("keeps long generated questions out of headings and preserves every word in the reader", async () => {
    await setLocale("en");
    const question = "Remove the archived builds from the staging environment? This permanently deletes the logs for all 43 builds and cannot be undone.";
    const title = "Decision needed: Remove the archived builds…";
    vi.mocked(useApprovals).mockReturnValue({
      data: [decision({ title, question, source: "deployment-manager" })], isLoading: false, error: null,
    } as never);
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));
    const detail = within(await screen.findByTestId("approvals-detail"));
    expect(await detail.findByRole("heading", { name: "Deployment Manager" })).toBeVisible();
    expect(detail.getAllByText(question)).toHaveLength(1);
    expect(detail.getByTestId("approval-question")).not.toHaveAttribute("role", "heading");
    const row = within(screen.getByTestId("approval-row-a"));
    expect(row.getAllByText("Deployment Manager")).toHaveLength(1);
    expect(row.getByText(question)).toBeVisible();
    expect(row.queryByText("Not reversible")).toBeNull();
  });

  it("keeps the decision brief and answer note while technical metadata toggles", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    const selectedDecision = decision({
      id: "ask-context", revision: 7,
      question: "Keep the release open?",
      bigPicture: "Protect the deployment window.",
      technicalDetails: "The image digest changed.",
    });
    vi.mocked(useApprovals).mockReturnValue({
      data: [selectedDecision],
      isLoading: false,
      error: null,
      refetch: vi.fn().mockResolvedValue({}),
    } as never);
    vi.mocked(answerApproval).mockRejectedValueOnce(new APIError(409, { code: "approval_changed", message: "Changed", category: "validation" }));
    const { renderWithProviders: render } = await import("../../../test-utils");
    render(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));

    const detail = await screen.findByTestId("approvals-detail");
    expect(within(detail).getByRole("heading", { name: "Keep the release open?" })).toBeVisible();
    expect(within(detail).getByText("Protect the deployment window.")).toBeVisible();
    expect(within(detail).getByText("The image digest changed.")).toBeVisible();
    const note = within(detail).getByTestId("approvals-note");
    await user.type(note, "inspect the rebuilt artifact");
    const summary = within(detail).getByText("Technical details");
    const event = within(detail).getByText("Event");
    expect(event).not.toBeVisible();
    await user.click(summary);
    expect(event).toBeVisible();
    await user.click(summary);
    expect(event).not.toBeVisible();
    expect(note).toHaveValue("inspect the rebuilt artifact");
    expect(answerApproval).not.toHaveBeenCalled();

    await user.click(within(detail).getByTestId("approvals-answer-recommended"));
    await waitFor(() => { expect(answerApproval).toHaveBeenCalledTimes(1); });
    expect(answerApproval).toHaveBeenCalledWith("ask-context", "yes", "inspect the rebuilt artifact", 7);
    expect(await screen.findByText(/choice is no longer current/i)).toBeVisible();
    expect(note).toHaveValue("inspect the rebuilt artifact");
    expect(screen.queryByTestId("approvals-already-resolved")).toBeNull();
  });
});

describe("ApprovalsDrawer decision actions", () => {
  it.each([
    ["desktop", "succeeds"], ["desktop", "fails"],
    ["mobile", "succeeds"], ["mobile", "fails"], ["mobile", "conflicts"],
  ])("keeps the next %s decision and draft when an earlier answer %s", async (viewport, outcome) => {
    const narrow = viewport === "mobile";
    mobile.mockReturnValue(narrow);
    if (narrow) useApprovalsStore.setState({ pendingDeepLinkId: "first" });
    await setLocale("en");
    const user = userEvent.setup();
    const first = decision({ id: "first", question: "Approve the first plan?", urgency: "high" });
    const next = decision({ id: "next", question: "Approve the next plan?" });
    const refetch = vi.fn().mockResolvedValue({});
    vi.mocked(useApprovals).mockReturnValue({ data: [first, next], isLoading: false, error: null, refetch } as never);
    let finishAnswer: (error?: Error) => void = () => {
      throw new Error("The fixture answer has not started");
    };
    vi.mocked(answerApproval).mockImplementationOnce(() => new Promise<void>((resolve, reject) => {
      finishAnswer = (error) => {
        if (error) reject(error);
        else resolve();
      };
    }));
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));

    const detail = within(screen.getByTestId("approvals-detail"));
    await user.type(detail.getByTestId("approvals-note"), "First review");
    await user.click(detail.getByTestId("approvals-answer-recommended"));
    expect(answerApproval).toHaveBeenCalledWith("first", "yes", "First review", 0);
    if (narrow) act(() => useApprovalsStore.setState({ pendingDeepLinkId: "next" }));
    else await user.click(screen.getByTestId("approval-row-next"));
    await user.type(detail.getByTestId("approvals-note"), "Next review");

    await act(async () => {
      finishAnswer(outcome === "conflicts"
        ? new APIError(409, { code: "approval_already_resolved", message: "Already resolved", category: "validation" })
        : outcome === "fails" ? new Error("First answer failed") : undefined);
      await Promise.resolve();
    });
    if (narrow) expect(screen.queryByRole("searchbox")).toBeNull();
    expect(detail.getByText(next.question)).toBeInTheDocument();
    expect(detail.getByTestId("approvals-note")).toHaveValue("Next review");
    expect(detail.queryByText("First answer failed")).toBeNull();
    expect(detail.getByTestId("approvals-answer-recommended")).toBeEnabled();
  });

  it("refuses missing, ambiguous, revised or expired choices at submission", () => {
    const ask = decision({});
    const [choice] = ask.options;
    if (!choice) throw new Error("Missing test choice");
    expect(currentChoice([{ ...ask }], ask, choice.key)).toBe(true);
    expect(currentChoice([], ask, choice.key)).toBe(false);
    expect(currentChoice([ask, ask], ask, choice.key)).toBe(false);
    expect(currentChoice([{ ...ask, updatedAt: "later" }], ask, choice.key)).toBe(false);
    for (const invalid of [
      { ...ask, options: [choice, choice] },
      { ...ask, deadline: new Date(Date.now() - 1).toISOString() },
      { ...ask, deadline: "invalid" },
    ]) expect(currentChoice([invalid], invalid, choice.key)).toBe(false);
  });

  it("refuses a relabelled option after an inbox refresh during confirmation", async () => {
    await setLocale("en");
    const user = userEvent.setup();
    vi.mocked(answerApproval).mockClear();
    const ask = decision({ reversible: false });
    const inbox = { data: [ask], isLoading: false, error: null, refetch: vi.fn() };
    vi.mocked(useApprovals).mockReturnValue(inbox as never);
    const props = { open: true, onClose: vi.fn() };
    const view = renderWithProviders(createElement(ApprovalsDrawer, props));
    await user.click(await screen.findByTestId("approvals-answer-recommended"));
    await screen.findByRole("alertdialog");
    vi.mocked(useApprovals).mockReturnValue({ ...inbox, data: [{
      ...ask, options: ask.options.map(option => ({ ...option, label: "Delete all" })),
    }] } as never);
    view.rerender(createElement(ApprovalsDrawer, props));
    await user.click(screen.getByTestId("approvals-confirm-confirm"));
    expect(answerApproval).not.toHaveBeenCalled();
    expect(await screen.findByText(/choice is no longer current/)).toBeVisible();
  });

  it.each([false, true])("confirms irreversible decisions and preserves drafts on conflict (changed=%s)", async (changed) => {
    await setLocale("en");
    const user = userEvent.setup();
    vi.mocked(answerApproval).mockClear();
    if (changed) vi.mocked(answerApproval).mockRejectedValueOnce(new APIError(409, { code: "approval_changed", message: "Changed", category: "validation" }));
    const irreversibleDecision = decision({
      id: "irreversible-approval",
      question: "Delete the deployment record?",
      reversible: false,
    });
    vi.mocked(useApprovals).mockReturnValue({
      data: [irreversibleDecision],
      isLoading: false,
      error: null,
      refetch: vi.fn().mockResolvedValue({}),
    } as never);
    vi.mocked(answerApproval).mockResolvedValue(undefined);
    renderWithProviders(createElement(ApprovalsDrawer, { open: true, onClose: vi.fn() }));

    const detail = await screen.findByTestId("approvals-detail");
    const answerButton = within(detail).getByTestId("approvals-answer-recommended");
    await user.click(answerButton);

    const dialog = await screen.findByRole("alertdialog");
    expect(dialog).toHaveAttribute("aria-modal", "true");
    const labelledBy = dialog.getAttribute("aria-labelledby");
    const describedBy = dialog.getAttribute("aria-describedby");
    expect(document.getElementById(labelledBy as string)?.textContent).toBe("Confirm your decision");
    expect(document.getElementById(describedBy as string)?.textContent).toContain("This can't be undone.");
    expect(document.getElementById(describedBy as string)?.textContent).toContain("Yes for: Delete the deployment record?");
    expect(answerApproval).not.toHaveBeenCalled();

    await user.click(within(dialog).getByTestId("approvals-confirm-cancel"));
    expect(screen.queryByRole("alertdialog")).not.toBeInTheDocument();
    expect(answerApproval).not.toHaveBeenCalled();

    await user.click(answerButton);
    const reopenedDialog = await screen.findByRole("alertdialog");
    await user.type(within(reopenedDialog).getByRole("textbox", { name: "Note (optional)" }), "Remove the outdated record");
    await user.click(within(reopenedDialog).getByTestId("approvals-confirm-confirm"));
    await waitFor(() => { expect(answerApproval).toHaveBeenCalledTimes(1); });
    expect(answerApproval).toHaveBeenCalledWith("irreversible-approval", "yes", "Remove the outdated record", 0);
    if (changed) {
      expect(await screen.findByText(/choice is no longer current/)).toBeVisible();
      expect(screen.queryByRole("alertdialog")).toBeNull();
      await user.click(answerButton);
      const retry = await screen.findByRole("alertdialog");
      expect(within(retry).getByRole("textbox")).toHaveValue("Remove the outdated record");
      expect(answerApproval).toHaveBeenCalledTimes(1);
      return;
    }
    expect(await screen.findByText("You chose Yes")).toHaveAttribute("role", "status");
  });
});

describe("parseApprovalsDeepLink", () => {
  it("opens on an explicit approval id", () => {
    expect(parseApprovalsDeepLink("?approval=ask-1")).toEqual({ open: true, decisionId: "ask-1" });
  });
  it("accepts the agent-manager authorization/run aliases", () => {
    expect(parseApprovalsDeepLink("?authorization=ask-9")).toEqual({ open: true, decisionId: "ask-9" });
    expect(parseApprovalsDeepLink("?run=ask-7")).toEqual({ open: true, decisionId: "ask-7" });
  });
  it("opens with no specific decision on the flag", () => {
    expect(parseApprovalsDeepLink("?approvals")).toEqual({ open: true, decisionId: null });
    expect(parseApprovalsDeepLink("?approvals=1")).toEqual({ open: true, decisionId: null });
  });
  it("does not open without an approvals param", () => {
    expect(parseApprovalsDeepLink("?foo=bar")).toEqual({ open: false, decisionId: null });
    expect(parseApprovalsDeepLink("")).toEqual({ open: false, decisionId: null });
  });
});

it("opens only the live session's pending decision for review without submitting consent", () => {
  const linked = { webConsoleSessionId: "s1" };
  useApprovalsStore.getState().setDecisions([
    decision({ ...linked, id: "share", question: "Share browser tab?" }),
    decision({ ...linked, id: "done", state: "answered" }),
    decision({ ...linked, id: "old", deadline: "2000-01-01T00:00:00Z" }),
    decision({ webConsoleSessionId: "s2" }),
    decision({ id: "unlinked" }),
  ]);
  renderWithProviders(createElement(ConversationApprovals, { sessionId: "s1" }));
  fireEvent.click(screen.getByRole("button"));
  expect(useApprovalsStore.getState()).toMatchObject({ pendingDeepLinkId: "share", shouldOpenDrawer: true });
  expect(answerApproval).not.toHaveBeenCalled();
  act(() => useApprovalsStore.getState().setDecisions([]));
  expect(screen.queryByRole("button")).toBeNull();
});
