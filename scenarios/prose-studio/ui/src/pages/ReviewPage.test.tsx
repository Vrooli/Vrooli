import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";

import { renderWithProviders } from "../test-utils";
import { strings } from "../consts/strings";
import { ReviewPage } from "./ReviewPage";

const LIST = {
  owner: "/owner",
  count: 2,
  items: [
    {
      deliverable_id: "outreach-aq-001",
      version: "v1",
      title: "Outreach first message · AQ-001",
      kind: "copy",
      line: "O15",
      at: "2026-12-18",
      summary: "First-touch outreach message to Console.dev.",
      review_prompt: "Would you send this exact message to this recipient?",
      source: "scenarios/content-desk/outreach/prepared/aquila-launch-partners/AQ-001/packet.md",
      number: { n: 6, basis: "check", confident: false },
      aspects: { mechanics: { n: 6, basis: "check", confident: false } },
      open: [{ finding: "mechanical check failed", severity: "high", owner: "prose-studio", action: "fix the output so the check passes", aspect: "mechanics" }],
      can_close: false,
    },
    {
      deliverable_id: "outreach-aq-002",
      version: "v1",
      title: "Outreach first message · AQ-002",
      kind: "copy",
      line: "O15",
      number: { n: 7, basis: "critic", confident: true },
      aspects: {},
      open: [],
      can_close: true,
    },
  ],
  trust: { "critic:prose-reader-v1": { trust: 0.5, trusted: false } },
};

const DETAIL = {
  ...LIST.items[0]!,
  copy: "Hi there — a specific, useful note that is ready to review.\n",
  copy_path: "/owner/outreach-aq-001/v1/copy.md",
  sha256: "abc",
  review_binding: "owner-copy-flags",
  parts: [],
  flags: [],
  dismissals: [],
  verdicts: [{ judge: "operator", decision: "revise", aspect: "prose", score: 4, at: "2026-12-17T01:00:00Z", note: "the opening is limp" }],
  critiques: [{ judge: "critic:check-tokens", aspect: "mechanics", score: 6, at: "2026-12-16T01:00:00Z" }],
  dispositions: [{ decision: "applied", at: "2026-12-17T02:00:00Z", note: "widened the hook" }],
};

const OWNERS = [
  { id: "prose-studio", kind: "scenario", path: "scenarios/prose-studio", description: "Owns the prose engine and review surface." },
  { id: "web-experience-design", kind: "skill", path: "scenarios/prompt-manager/store/skills/packs/core/web-experience-design/SKILL.md", description: "Designs distinctive pages." },
];

function mockApi(recorded: unknown[], sent: { both?: boolean } = {}) {
  return vi.spyOn(globalThis, "fetch").mockImplementation((input, init) => {
    const url = typeof input === "string" ? input : input instanceof URL ? input.href : "";
    if (url.includes("/api/v1/review/owners")) {
      return Promise.resolve(new Response(JSON.stringify(OWNERS), { status: 200 }));
    }
    if (init?.method === "POST" && url.includes("/flag")) {
      recorded.push({ flag: JSON.parse((init.body ?? "{}") as string) });
      return Promise.resolve(new Response(JSON.stringify([{ deliverable_id: "outreach-aq-002" }]), { status: 200 }));
    }
    if (init?.method === "POST" && url.includes("/verdict")) {
      recorded.push(JSON.parse((init.body ?? "{}") as string));
      return Promise.resolve(new Response(JSON.stringify({ deliverable_id: "outreach-aq-001", version: "v1", decision: "rate_only" }), { status: 200 }));
    }
    if (url.includes("/api/v1/review/items/outreach-aq-001")) {
      return Promise.resolve(new Response(JSON.stringify(DETAIL), { status: 200 }));
    }
    void sent;
    return Promise.resolve(new Response(JSON.stringify(LIST), { status: 200 }));
  });
}

async function openDraft() {
  fireEvent.click(await screen.findByTestId("review-item-outreach-aq-001"));
  await screen.findByTestId("review-copy");
}

describe("ReviewPage", () => {
  afterEach(() => { cleanup(); vi.restoreAllMocks(); });

  it("lists the waiting copy and opens the exact text with what is open", async () => {
    mockApi([]);
    renderWithProviders(<ReviewPage />);
    await screen.findByText(DETAIL.title);
    await openDraft();
    expect(screen.getByTestId("review-copy")).toHaveTextContent("ready to review");
    expect(screen.getByText(DETAIL.open[0]!.finding)).toBeInTheDocument();
    expect(screen.getByText(DETAIL.review_prompt!)).toBeInTheDocument();
  });

  it("shows the thread of checks, your verdict and the owner's reply", async () => {
    mockApi([]);
    renderWithProviders(<ReviewPage />);
    await openDraft();
    const thread = within(screen.getByTestId("review-thread"));
    expect(thread.getByText(DETAIL.verdicts[0]!.note)).toBeInTheDocument();
    expect(thread.getByText(DETAIL.dispositions[0]!.note)).toBeInTheDocument();
    expect(thread.getByText(/revise/)).toBeInTheDocument();
  });

  it("records a rating and a decision as separate operator verdicts", async () => {
    const recorded: unknown[] = [];
    mockApi(recorded);
    renderWithProviders(<ReviewPage />);
    await openDraft();

    const composer = within(screen.getByTestId("review-composer"));
    fireEvent.change(screen.getByRole("slider", { name: "Overall" }), { target: { value: "8" } });
    fireEvent.change(screen.getByTestId("review-decision"), { target: { value: "approve" } });
    fireEvent.change(screen.getByTestId("review-comment"), { target: { value: "Specific and honest; keep it." } });
    fireEvent.click(composer.getByTestId("review-send"));

    await waitFor(() => expect(recorded.length).toBe(2));
    const rating = recorded.find((row) => (row as { aspect?: string }).aspect === "overall") as { decision: string; score: number };
    const decision = recorded.find((row) => (row as { decision?: string }).decision === "approve") as { note: string };
    expect(rating.decision).toBe("rate_only");
    expect(rating.score).toBe(8);
    expect(rating).toMatchObject({ version: "v1", sha256: "abc", review_binding: "owner-copy-flags" });
    expect(decision.note).toBe("Specific and honest; keep it.");
  });

  it("routes a process finding to a named owner", async () => {
    const recorded: unknown[] = [];
    mockApi(recorded);
    renderWithProviders(<ReviewPage />);
    await openDraft();

    fireEvent.click(screen.getByTestId("review-owner-toggle"));
    fireEvent.change(await screen.findByTestId("review-owner"), { target: { value: "prose-studio" } });
    fireEvent.change(screen.getByTestId("review-comment"), { target: { value: "Cold openers like this read flat in general." } });
    fireEvent.click(within(screen.getByTestId("review-composer")).getByTestId("review-send"));

    await waitFor(() => expect(recorded.length).toBe(1));
    const finding = recorded[0] as { owner?: string; decision: string; note?: string };
    expect(finding.owner).toBe("prose-studio");
    expect(finding.decision).toBe("feedback_only");
    expect(finding.note).toContain("flat in general");
  });

  it("attaches a quoted passage to the review as a part finding", async () => {
    const recorded: unknown[] = [];
    mockApi(recorded);
    renderWithProviders(<ReviewPage />);
    await openDraft();

    const copy = screen.getByTestId("review-copy");
    const selection = { toString: () => "a specific, useful note", anchorNode: copy.firstChild, contains: () => true };
    vi.spyOn(window, "getSelection").mockReturnValue(selection as unknown as Selection);
    fireEvent.click(screen.getByTestId("review-quote"));
    expect(screen.getByTestId("review-quotes")).toHaveTextContent("a specific, useful note");

    fireEvent.change(screen.getByTestId("review-decision"), { target: { value: "revise" } });
    fireEvent.click(within(screen.getByTestId("review-composer")).getByTestId("review-send"));

    await waitFor(() => expect(recorded.length).toBeGreaterThanOrEqual(1));
    const finding = recorded[0] as { parts?: { kind: string; quote?: string }[]; decision: string };
    expect(finding.parts?.[0]?.kind).toBe("passage");
    expect(finding.parts?.[0]?.quote).toBe("a specific, useful note");
    expect(finding.decision).toBe("revise");
  });

  it("flags related drafts for one aspect alongside the review", async () => {
    const recorded: unknown[] = [];
    mockApi(recorded);
    renderWithProviders(<ReviewPage />);
    await openDraft();

    const targets = within(screen.getByTestId("review-flag-targets"));
    fireEvent.click(targets.getByRole("checkbox"));
    fireEvent.change(screen.getByTestId("review-flag-aspect"), { target: { value: "prose" } });
    fireEvent.change(screen.getByTestId("review-decision"), { target: { value: "revise" } });
    fireEvent.click(within(screen.getByTestId("review-composer")).getByTestId("review-send"));

    const flag = await waitFor(() => {
      const row = recorded.find((entry) => (entry as { flag?: unknown }).flag) as { flag: { aspect: string; targets: string[] } } | undefined;
      expect(row).toBeTruthy();
      return row!;
    });
    expect(flag.flag.aspect).toBe("prose");
    expect(flag.flag).toMatchObject({ sourceVersion: "v1", targetVersions: { "outreach-aq-002": "v1" } });
    expect(flag.flag.targets).toEqual(["outreach-aq-002"]);
  });

  it("shows the ledger error without losing the surface", async () => {
    vi.spyOn(globalThis, "fetch").mockResolvedValue(new Response(JSON.stringify({ code: "internal", message: "store down" }), { status: 500 }));
    renderWithProviders(<ReviewPage />);
    await screen.findByRole("alert");
    expect(screen.getByRole("alert")).toHaveTextContent("store down");
  });

  it("filters the draft rail by name", async () => {
    mockApi([]);
    renderWithProviders(<ReviewPage />);
    await screen.findByTestId("review-item-outreach-aq-002");
    fireEvent.change(screen.getByTestId("review-rail-search"), { target: { value: "AQ-002" } });
    expect(screen.getByTestId("review-item-outreach-aq-002")).toBeInTheDocument();
    expect(screen.queryByTestId("review-item-outreach-aq-001")).not.toBeInTheDocument();
  });

  it("switches to Inputs to see how the draft was made", async () => {
    mockApi([]);
    renderWithProviders(<ReviewPage />);
    await openDraft();
    fireEvent.click(screen.getByTestId("review-tab-inputs"));
    const inputs = within(screen.getByTestId("review-inputs"));
    expect(inputs.getByText(strings.reviewLedger.source2)).toBeInTheDocument();
    expect(inputs.getByText(strings.reviewLedger.aspectScores)).toBeInTheDocument();
    fireEvent.click(screen.getByTestId("review-tab-feedback"));
    expect(screen.getByTestId("review-composer")).toBeInTheDocument();
  });
});
