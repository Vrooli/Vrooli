import { beforeEach as beforeWorkspaceTest } from "vitest";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
beforeWorkspaceTest(async () => {
  await setLocale("en");
});
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { renderWithProviders } from "../test-utils";
import { studioApi } from "../api/studio";
import { EvidencePanel } from "../features/research";
import { WritingStudioPage } from "./WritingStudioPage";

const run = (overrides: Record<string, unknown> = {}) => ({
  id: "run-1",
  status: "done" as const,
  request: {
    message: "A thank you note",
    model: "write.human",
    mode: "agent" as const,
    research: true,
    localOnly: false,
    count: 2,
  },
  drafts: ["Draft one", "Draft two"],
  createdAt: "2026-12-14T12:00:00.000Z",
  ...overrides,
});
const json = (value: unknown) =>
  Promise.resolve(
    new Response(JSON.stringify(value), {
      status: 200,
      headers: { "content-type": "application/json" },
    }),
  );

describe("WritingStudioPage", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("loads two drafts and lets the writer edit each version", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation((input) =>
      (input instanceof Request ? input.url : input.toString()).endsWith(
        "/situations",
      )
        ? json([])
        : (input instanceof Request ? input.url : input.toString()).endsWith(
              "/runs?view=summary",
            )
          ? json([])
          : json(
              run({
                steps: [
                  {
                    name: "draft",
                    role: "write.human",
                    model: "actual-model",
                    provider: "local-provider",
                    inputTokens: 570,
                    outputTokens: 85,
                    costMicros: 1200,
                  },
                ],
              }),
            ),
    );
    renderWithProviders(<WritingStudioPage />);
    fireEvent.change(screen.getByLabelText(en.workspace.writingBrief), {
      target: { value: "A thank you note" },
    });
    fireEvent.click(screen.getByRole("button", { name: en.workspace.research }));
    fireEvent.click(screen.getByRole("button", { name: "Write two drafts" }));
    const first = await screen.findByLabelText(en.workspace.editFirstDraft);
    await waitFor(() => expect(first).toHaveValue("Draft one"));
    fireEvent.click(screen.getByText(/Model usage · actual-model/));
    expect(screen.getByText(/local-provider · actual-model/)).toBeVisible();
    expect(
      screen.getByText(/Input tokens 570 · Output tokens 85 · 0.001200 USD/),
    ).toBeVisible();
    fireEvent.click(screen.getByRole("tab", { name: "A different angle" }));
    expect(screen.getByLabelText(en.workspace.editSecondDraft)).toHaveValue(
      "Draft two",
    );
    fireEvent.change(screen.getByLabelText(en.workspace.editSecondDraft), {
      target: { value: "My revised version" },
    });
    expect(screen.getByLabelText(en.workspace.editSecondDraft)).toHaveValue(
      "My revised version",
    );
  });

  it("compares the selected edited draft with the run's original material", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = input instanceof Request ? input.url : input.toString();
      if (url.endsWith("/situations") || url.endsWith("/runs?view=summary")) return json([]);
      return json(run({ request: { message: "Original brief", context: "Original source notes" }, evidence: { summary: "Research evidence for this run" } }));
    });
    renderWithProviders(<WritingStudioPage />);
    fireEvent.change(screen.getByLabelText(en.workspace.writingBrief), { target: { value: "Current brief" } });
    fireEvent.click(screen.getByRole("button", { name: en.workspace.research }));
    fireEvent.click(screen.getByRole("button", { name: "Write two drafts" }));
    await waitFor(() => expect(screen.getByLabelText(en.workspace.editFirstDraft)).toHaveValue("Draft one"));
    fireEvent.click(screen.getByText(/Compare claims with source material/));
    expect(screen.getByText(/Human verification is needed/)).toBeVisible();
    expect(screen.getByText(/Original brief/)).toBeVisible();
    expect(screen.getByText(/Original source notes/)).toBeVisible();
    fireEvent.change(screen.getByLabelText(en.workspace.writingBrief), { target: { value: "Changed brief" } });
    fireEvent.click(screen.getByRole("tab", { name: "A different angle" }));
    fireEvent.change(screen.getByLabelText(en.workspace.editSecondDraft), { target: { value: "Revised factual claim" } });
    expect(within(screen.getByRole("region", { name: "Selected draft for review" })).getByText(/Revised factual claim/)).toBeVisible();
    expect(screen.getByText(/Original brief/)).toBeVisible();
    fireEvent.click(screen.getByRole("button", { name: /View Sources evidence panel/ }));
    expect(screen.getByText(/Research evidence for this run/)).toBeVisible();
  });

  it("polls queued guidance previews without replacing editor text", async () => {
    let runChecks = 0;
    vi.spyOn(globalThis, "fetch").mockImplementation((input, init) => {
      const url = input instanceof Request ? input.url : input.toString();
      if (url.endsWith("/situations")) return json([]);
      if (url.endsWith("/runs?view=summary")) return json([]);
      if (url.endsWith("/write"))
        return json(
          run({ id: "preview-1", status: "queued", drafts: undefined }),
        );
      if (url.endsWith("/preview-1"))
        return json(
          run({
            id: "preview-1",
            status: ++runChecks > 0 ? "done" : "running",
            guidance: ["Lead with a specific detail."],
            drafts: undefined,
          }),
        );
      if (url.endsWith("/situations") && init?.method === "PUT")
        return json({});
      return json([]);
    });
    renderWithProviders(<WritingStudioPage />);
    fireEvent.change(screen.getByLabelText(en.workspace.editFirstDraft), {
      target: { value: "Keep this exact text" },
    });
    fireEvent.change(screen.getByLabelText(en.workspace.writingBrief), {
      target: { value: "A warm note" },
    });
    fireEvent.click(screen.getByRole("button", { name: "Preview guidance" }));
    expect(
      await screen.findByText(/Lead with a specific detail/),
    ).toBeInTheDocument();
    expect(screen.getByLabelText(en.workspace.editFirstDraft)).toHaveValue(
      "Keep this exact text",
    );
    expect(screen.getByText(/No draft was written/)).toBeInTheDocument();
  });

  it("uses the saved opening for local review across tools, with a reversible desk-only override", async () => {
    const w = en.workspace;
    const opening = {
      id: "role",
      title: "Analyst",
      company: "Studio",
      description: "Go and SQL",
    };
    const saved = run({
      request: {
        message: "My application",
        openingId: "role",
        situation: "resume",
      },
      material: { opening },
      situation: { id: "resume", readerProfile: "resume" },
    });
    const comparisons: unknown[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation((input, init) => {
      const url = input instanceof Request ? input.url : input.toString();
      if (url.endsWith("/runs?view=summary")) return json([saved]);
      if (url.endsWith("/resume/match")) {
        comparisons.push(
          JSON.parse(typeof init?.body === "string" ? init.body : "{}"),
        );
        return json({
          score: 50,
          matched: ["go"],
          missing: ["sql"],
          limitations: [],
        });
      }
      return json([]);
    });
    renderWithProviders(<WritingStudioPage />);
    const click = (name: string) =>
      fireEvent.click(screen.getByRole("button", { name }));
    click(w.draftHistory);
    fireEvent.click(
      await screen.findByRole("button", { name: /My application/ }),
    );
    click(w.exportAndInspectionTools);
    const job = () => screen.getByLabelText(w.jobDescription);
    expect(job()).toHaveValue("Go and SQL");
    expect(screen.getByText(w.reviewOpening)).toBeVisible();
    click(w.compareWithJob);
    expect(await screen.findByText(/50%/)).toBeVisible();
    expect(comparisons).toEqual([{ resume: "Draft one", job: "Go and SQL" }]);
    fireEvent.change(job(), { target: { value: "Python" } });
    expect(screen.queryByText(/50%/)).toBeNull();
    click(w.pdfWord);
    click(w.readerView);
    expect(job()).toHaveValue("Python");
    expect(screen.getByText(w.reviewOverride)).toBeVisible();
    click(w.restorePosting);
    expect(job()).toHaveValue("Go and SQL");
    click(w.closePanel);
    click(w.newPage);
    click(w.exportAndInspectionTools);
    expect(job()).toHaveValue("");
    expect(screen.queryByText(w.reviewOpening)).toBeNull();
  });

  it.each([
    [true, false],
    [false, false],
    [false, true],
  ])(
    "keeps local edits from version two when reusing a saved run (manual %s, focused %s)",
    async (manual, focused) => {
      const w = en.workspace;
      const original = run({ sources: ["https://example.org/one"] });
      vi.spyOn(studioApi, "runs").mockResolvedValue([original]);
      vi.spyOn(studioApi, "situations").mockResolvedValue([]);
      const saved = run({
        id: "local",
        request: { message: "updated", localOnly: true },
        drafts: ["Updated"],
      });
      const save = vi.spyOn(studioApi, "save").mockResolvedValue(saved);
      const write = vi.spyOn(studioApi, "write").mockResolvedValue(saved);
      const click = (name: string) =>
        fireEvent.click(screen.getByRole("button", { name }));
      renderWithProviders(<WritingStudioPage />);
      click(w.draftHistory);
      fireEvent.click(
        await screen.findByRole("button", { name: /A thank you note/ }),
      );
      fireEvent.click(screen.getByRole("tab", { name: w.alternate }));
      fireEvent.change(screen.getByLabelText(w.editSecondDraft), {
        target: { value: "Edited two" },
      });
      fireEvent.click(screen.getByText(w.reuseRun));
      if (manual) click(w.saveRevision);
      else {
        expect(
          screen.getByRole("button", { name: w.reviseLocally }),
        ).toBeDisabled();
        fireEvent.change(screen.getByLabelText(w.revisionInstruction), {
          target: { value: "Tighten" },
        });
        if (focused) {
          fireEvent.click(screen.getByLabelText(w.focusEdit));
          const field = screen.getByLabelText(w.passage);
          fireEvent.change(field, { target: { value: "not in draft" } });
          expect(
            screen.getByRole("button", { name: w.reviseLocally }),
          ).toBeDisabled();
          fireEvent.change(field, { target: { value: "two" } });
        }
        click(w.reviseLocally);
      }
      await waitFor(() =>
        expect(screen.getByLabelText(w.editFirstDraft)).toHaveValue("Updated"),
      );
      expect(manual ? save : write).toHaveBeenCalledWith({
        revisionOf: "run-1",
        version: 2,
        draft: "Edited two",
        message: manual ? "" : "Tighten",
        ...(manual ? {} : { count: 2 }),
        ...(focused ? { passage: "two" } : {}),
      });
      expect(manual ? write : save).not.toHaveBeenCalled();
      expect(screen.getByRole("button", { name: w.localOnly })).toHaveAttribute(
        "aria-pressed",
        "true",
      );
    },
  );

  it("fetches a full record only after selecting its compact history entry", async () => {
    const full = run();
    const paths: string[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = input instanceof Request ? input.url : input.toString();
      paths.push(url);
      if (url.endsWith("/runs?view=summary"))
        return json([
          {
            id: full.id,
            summary: true,
            createdAt: full.createdAt,
            status: "done",
            request: { message: "Short label" },
          },
        ]);
      if (url.endsWith("/runs/run-1")) return json(full);
      return json([]);
    });
    renderWithProviders(<WritingStudioPage />);
    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.openHistory }),
    );
    const row = await screen.findByRole("button", { name: /Short label/ });
    expect(paths.some((url) => url.endsWith("/runs/run-1"))).toBe(false);
    fireEvent.click(row);
    await waitFor(() =>
      expect(screen.getByLabelText(en.workspace.editFirstDraft)).toHaveValue(
        "Draft one",
      ),
    );
    expect(paths.filter((url) => url.endsWith("/runs/run-1"))).toHaveLength(1);
    expect(screen.getByLabelText(en.workspace.writingBrief)).toHaveValue(
      "A thank you note",
    );
  });

  it("shows saved request options and restores them from history", async () => {
    const saved = run({
      request: {
        message: "A thank you note",
        context: "Mention Tuesday",
        model: "write.human",
        mode: "agent",
        research: true,
        localOnly: false,
        count: 2,
      },
    });
    vi.spyOn(globalThis, "fetch").mockImplementation((input) =>
      (input instanceof Request ? input.url : input.toString()).endsWith(
        "/situations",
      )
        ? json([])
        : (input instanceof Request ? input.url : input.toString()).endsWith(
              "/runs?view=summary",
            )
          ? json([saved])
          : json([]),
    );
    renderWithProviders(<WritingStudioPage />);
    fireEvent.click(screen.getByRole("button", { name: "Open history" }));
    fireEvent.click(
      await screen.findByRole("button", { name: /A thank you note/ }),
    );
    expect(screen.getByLabelText(en.workspace.writingBrief)).toHaveValue(
      "A thank you note",
    );
    expect(
      screen.getByRole("button", { name: /Agent mode/ }),
    ).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Research/ })).toHaveAttribute(
      "aria-pressed",
      "true",
    );
    expect(screen.getByLabelText(en.workspace.editFirstDraft)).toHaveValue(
      "Draft one",
    );
  });
});

describe("Writing workspace actions", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });
  const button = (name: string | RegExp) =>
    screen.getByRole("button", { name });
  const input = (name: string | RegExp, value: string) =>
    fireEvent.change(screen.getByLabelText(name), { target: { value } });
  const email = {
    pinned: true,
    id: "email",
    title: "Email",
    description: "A client note",
    instructions: "Start with the ask",
    examples: ["Request an update"],
    skills: [],
  };
  function setup(extraSituations: (typeof email)[] = []) {
    const requests: { path: string; body?: unknown }[] = [];
    const situations = [email, ...extraSituations];
    vi.spyOn(globalThis, "fetch").mockImplementation((url, init) => {
      const path = url instanceof Request ? url.url : url.toString();
      const body: unknown =
        typeof init?.body === "string" ? JSON.parse(init.body) : undefined;
      requests.push({ path, body });
      if (init?.method === "PUT") {
        const item = { ...(body as typeof email), id: "pitch" };
        situations.push(item);
        return json(item);
      }
      if (path.endsWith("/situations")) return json(situations);
      if (path.endsWith("/runs?view=summary")) return json([]);
      if (path.endsWith("/write"))
        return json(run({ status: "queued", drafts: [] }));
      return json(run());
    });
    renderWithProviders(<WritingStudioPage />);
    return requests;
  }
  it("discloses the additional review when a social post is selected", async () => {
    setup([{ ...email, id: "social-post", title: "Social post" }]);
    expect(screen.getByText(/additional model review/)).toHaveTextContent(/auto-select/);
    expect(screen.queryByText(/cold-read model call/)).not.toBeInTheDocument();
    fireEvent.click(button(en.workspace.localOnly));
    expect(screen.getByText(/cold-read model call/)).toHaveTextContent(/auto-select.*separate local cold-read model call/);
    fireEvent.click(await screen.findByRole("button", { name: "Social post" }));
    expect(screen.getByText(/additional model review/)).toHaveTextContent(/model call.*cost more.*separate local cold-read model call/);
    fireEvent.click(button(en.workspace.localOnly));
    expect(screen.queryByText(/cold-read model call/)).not.toBeInTheDocument();
    fireEvent.click(button(en.workspace.localOnly));
    fireEvent.click(button("Email"));
    expect(screen.queryByText(/additional model review/)).not.toBeInTheDocument();
    expect(screen.queryByText(/cold-read model call/)).not.toBeInTheDocument();
  });
  it("uses a selected voice locally without putting example text in the writing request", async () => {
    const requests = setup();
    vi.spyOn(studioApi, "voices").mockResolvedValue([]);
    const save = vi
      .spyOn(studioApi, "saveVoice")
      .mockResolvedValue({ key: "my-note", version: 1 });
    await screen.findByRole("button", { name: "Email" });
    input(en.workspace.writingBrief, "Write a project update");
    input(en.workspace.editFirstDraft, "Existing sample.");
    fireEvent.click(screen.getByText(en.workspace.voiceTitle));
    const add = await screen.findByRole("button", {
      name: en.workspace.newVoice,
    });
    await waitFor(() => expect(add).toBeEnabled());
    fireEvent.click(add);
    input(en.workspace.voiceKey, "my-note");
    fireEvent.click(button(en.workspace.useDraftSample));
    fireEvent.click(button(en.workspace.saveVoice));
    await waitFor(() => expect(button(en.workspace.research)).toBeDisabled());
    expect(save).toHaveBeenCalledWith(
      expect.objectContaining({
        key: "my-note",
        exemplars: ["Existing sample."],
      }),
    );
    fireEvent.click(button(en.workspace.clearThisDraft));
    fireEvent.click(button(en.workspace.writeTwo));
    const body = requests.find((r) => r.path.endsWith("/write"))?.body;
    expect(body).toMatchObject({
      voice: "my-note",
      localOnly: true,
      research: false,
    });
    expect(JSON.stringify(body)).not.toContain("Existing sample.");
    await screen.findByDisplayValue(/^Draft one$/, {}, { timeout: 4000 });
  });
  it("sends either a public question or exact pages and prevents an empty page selection", async () => {
    const requests = setup();
    await screen.findByRole("button", { name: "Email" });
    input(en.workspace.writingBrief, "Private client request");
    expect(button(en.workspace.research)).toHaveAttribute("aria-pressed", "true");
    fireEvent.click(button(en.workspace.writeTwo));
    expect(screen.getByRole("alert")).toHaveTextContent(en.workspace.queryHint);
    expect(requests.some((r) => r.path.endsWith("/write"))).toBe(false);
    input("Creative freedom", "open");
    input(en.workspace.publicQuestion, "Public topic");
    fireEvent.click(screen.getByLabelText(en.workspace.usePages));
    fireEvent.click(button(en.workspace.writeTwo));
    expect(screen.getByRole("alert")).toHaveTextContent(en.workspace.addSource);
    expect(requests.some((r) => r.path.endsWith("/write"))).toBe(false);
    input(
      en.workspace.pageList,
      " https://example.org/a \nhttps://example.net/b",
    );
    fireEvent.click(button(en.workspace.writeTwo));
    const request = requests.find((r) => r.path.endsWith("/write"))?.body;
    expect(request).toMatchObject({
      creativeFreedom: "open",
      research: true,
      sourceUrls: ["https://example.org/a", "https://example.net/b"],
    });
    expect(request).not.toHaveProperty("researchQuery");
    await screen.findByDisplayValue(/^Draft one$/, {}, { timeout: 4000 });
  });
  it("keeps a supplied excerpt local without starting another lookup", async () => {
    const requests = setup();
    await screen.findByRole("button", { name: "Email" });
    input(en.workspace.writingBrief, "Write a workshop reminder");
    fireEvent.click(button(en.workspace.localOnly));
    fireEvent.click(screen.getByText(en.workspace.browserSources));
    fireEvent.click(button(en.workspace.addExcerpt));
    input(en.workspace.browserURL, "https://example.org/schedule");
    input(en.workspace.browserText, "The workshop opens on Tuesday.");
    input(en.workspace.browserTime, "2026-01-04T08:15:00Z");
    fireEvent.click(button(en.workspace.writeTwo));
    expect(requests.find((r) => r.path.endsWith("/write"))?.body).toMatchObject(
      {
        localOnly: true,
        research: false,
        browserSources: [
          {
            url: "https://example.org/schedule",
            excerpt: "The workshop opens on Tuesday.",
            retrievedAt: "2026-01-04T08:15:00Z",
          },
        ],
      },
    );
    await screen.findByDisplayValue(/^Draft one$/, {}, { timeout: 4000 });
  });
  it.each([0, 1])(
    "resumes from an excerpt with %i unread pages",
    async (remainingPages) => {
      const saved = "https://saved.example";
      const unread = "https://unread.example";
      const pages = remainingPages
        ? [saved, "https://failed.example", unread]
        : undefined;
      vi.spyOn(studioApi, "handoff").mockResolvedValue({
        runId: "run-1",
        remainingPages,
        retainedPages: remainingPages ? 1 : 0,
        acceptsExcerpt: true,
      });
      const recover = vi.spyOn(studioApi, "recover").mockResolvedValue({
        id: "new",
        recoveredFrom: "run-1",
        status: "queued",
      });

      const onResume = vi.fn();
      renderWithProviders(
        <EvidencePanel
          onResume={onResume}
          run={run({
            request: { message: "private", sourceUrls: pages },
            evidence: {
              query: "Private brief",
              recovery: [
                {
                  action: remainingPages ? "user_review" : "source_discovery",
                  url: remainingPages
                    ? "https://failed.example/?secret=yes"
                    : undefined,
                  reason: "no_candidates",
                  skill: "browser-agent-access",
                  instruction: "Find primary sources.",
                },
              ],
            },
          })}
        />,
      );
      fireEvent.click(screen.getByText(en.workspace.agentInstructions));
      const handoff = screen.getByRole("textbox");
      if (!(handoff instanceof HTMLTextAreaElement))
        throw new Error("missing handoff text");
      expect(handoff.value).not.toContain("Private brief");
      fireEvent.click(button(en.workspace.resumeExcerpt));
      const url = await screen.findByLabelText(en.workspace.browserURL);
      expect(url).toHaveValue(remainingPages ? "https://failed.example/" : "");
      input(en.workspace.browserURL, "https://permitted.example/");
      input(en.workspace.browserText, "Tuesday");
      input(en.workspace.browserTime, "2026-05-02T11:00:00Z");
      const submit = button(
        remainingPages ? en.workspace.resumeFetch : en.workspace.resumeLocal,
      );
      if (remainingPages) {
        expect(submit).toBeDisabled();
        expect(screen.getByText(unread)).toBeVisible();
        expect(screen.queryByText(saved)).toBeNull();
        fireEvent.click(screen.getByLabelText(en.workspace.permitUnread));
      }
      expect(recover).not.toHaveBeenCalled();
      fireEvent.click(submit);
      await waitFor(() => expect(onResume).toHaveBeenCalledWith("new"));
      expect(recover).toHaveBeenCalledWith(
        "run-1",
        {
          url: "https://permitted.example/",
          excerpt: "Tuesday",
          retrievedAt: "2026-05-02T11:00:00Z",
        },
        !!remainingPages,
      );
    },
  );
  it("shows citations, retained passages and gaps without linking unsafe URLs", () => {
    renderWithProviders(
      <EvidencePanel
        run={run({
          evidence: {
            query: "Private request copied into fallback",
            recovery: [
              {
                url: "https://example.org/page?hidden=value#account",
                action: "user_review",
                reason: "access_restricted",
                instruction: "Ask the reader",
                skill: "browser-agent-access",
                httpStatus: 403,
              },
            ],
            summary: "Autumn",
            gaps: ["engine unavailable"],
            citations: [
              {
                title: "Original article",
                url: "https://example.org/source",
                retrievedAt: "2026-01-01",
                excerpt: "Retained text",
                truncated: true,
              },
              { title: "Rejected", url: "javascript:void(0)" },
            ],
          },
        })}
      />,
    );
    expect(
      screen.getByRole("link", { name: /Original article/ }),
    ).toHaveAttribute("href", "https://example.org/source");
    expect(screen.getByText(/engine unavailable/)).toBeVisible();
    fireEvent.click(screen.getByText(en.workspace.agentInstructions));
    const handoff = screen.getByRole("textbox");
    fireEvent.focus(handoff);
    expect((handoff as HTMLTextAreaElement).value).toContain(
      "browser-agent-access",
    );
    expect((handoff as HTMLTextAreaElement).value).not.toContain(
      "Private request",
    );
    expect((handoff as HTMLTextAreaElement).value).toContain(
      "--browser-source",
    );
    expect((handoff as HTMLTextAreaElement).value).toContain(
      "https://example.org/page",
    );
    expect((handoff as HTMLTextAreaElement).value).not.toContain(
      "hidden=value",
    );
    expect((handoff as HTMLTextAreaElement).value).toContain(
      "vrooli browser capabilities",
    );
    fireEvent.click(screen.getByText(en.workspace.sourceCut));
    expect(screen.getByText(/Retained text/)).toBeVisible();
  });
  it("filters by example and duplicates a playbook without replacing the original", async () => {
    const requests = setup();
    await screen.findByRole("button", { name: "Email" });
    fireEvent.click(button(en.workspace.situationLibraryLabel));
    input(en.workspace.searchSituations, "no match");
    expect(screen.getByText(en.workspace.noMatchingSituations)).toBeVisible();
    input(en.workspace.searchSituations, "update");
    fireEvent.click(button("Duplicate Email"));
    expect(screen.getByLabelText(en.workspace.instructions)).toHaveValue(
      "Start with the ask",
    );
    expect(screen.getByLabelText(en.workspace.pinSituation)).not.toBeChecked();
    input(en.workspace.title, "Buyer follow up");
    fireEvent.click(button(en.workspace.saveSituation));
    await screen.findByRole("heading", { name: "Buyer follow up" });
    const body = requests.find((r) => r.body)?.body;
    expect(body).not.toHaveProperty("id");
    expect(body).toMatchObject({
      title: "Buyer follow up",
      examples: ["Request an update"],
    });
  });
  it("creates a reusable situation with skills, examples and a speaking pace, then reopens it", async () => {
    const requests = setup();
    await screen.findByRole("button", { name: "Email" });
    fireEvent.click(button(en.workspace.situationLibraryLabel));
    fireEvent.click(button(en.workspace.createASituation));
    input(en.workspace.title, "My pitch");
    input(en.workspace.description, "Client outreach");
    input(en.workspace.instructions, "State the deliverable");
    input(/Prompt Manager skills/, "writing-standards\ncreative-pairs");
    input(/Examples/, "First\nSecond");
    input(/Speaking pace/, "150");
    fireEvent.click(screen.getByLabelText(en.workspace.pinSituation));
    input(en.workspace.documentProfile, "resume");
    fireEvent.click(button(en.workspace.saveSituation));
    expect(
      await screen.findByRole("heading", { name: "My pitch" }),
    ).toBeInTheDocument();
    expect(requests.find((x) => x.body)?.body).toMatchObject({
      title: "My pitch",
      pinned: true,
      readerProfile: "resume",
      wordsPerMinute: 150,
      skills: ["writing-standards", "creative-pairs"],
      examples: ["First", "Second"],
    });
    fireEvent.click(button(en.workspace.situationLibraryLabel));
    fireEvent.click(button(/Edit My pitch/));
    expect(screen.getByLabelText(en.workspace.instructions)).toHaveValue(
      "State the deliverable",
    );
    fireEvent.click(button(en.workspace.cancel));
    fireEvent.click(button(en.workspace.autoSelectFromMyBrief));
    expect(screen.queryByRole("dialog")).not.toBeInTheDocument();
  });
  it("links a portfolio selection and rejects unsafe targets", async () => {
    setup();
    await screen.findByRole("button", { name: "Email" });
    input(en.workspace.editFirstDraft, "My work");
    const editor = screen.getByLabelText<HTMLTextAreaElement>(
      en.workspace.editFirstDraft,
    );
    editor.setSelectionRange(3, 7);
    fireEvent.click(button(en.workspace.insertLink));
    expect(screen.getByLabelText(en.workspace.linkLabel)).toHaveValue("work");
    const insert = screen.getAllByRole("button", {
      name: en.workspace.insertLink,
    })[1]!;
    input(en.workspace.linkAddress, "file:///tmp");
    expect(insert).toBeDisabled();
    input(en.workspace.linkAddress, "https://example.org/work");
    fireEvent.click(insert);
    expect(editor).toHaveValue("My [work](https://example.org/work)");
  });
  it("saves visual edits in the same format used by Word and restores them in source view", async () => {
    const previous = Object.getOwnPropertyDescriptor(document, "execCommand");
    Object.defineProperty(document, "execCommand", {
      configurable: true,
      value: vi.fn(),
    });
    try {
      const requests = setup();
      await screen.findByRole("button", { name: "Email" });
      input(
        en.workspace.editFirstDraft,
        "# Work\n• **Tested** checkout\n[Portfolio](https://example.org)",
      );
      fireEvent.click(button(en.workspace.editVisual));
      const editor = screen.getByRole("textbox", {
        name: en.workspace.editFirstDraft,
      });
      expect(editor.querySelector("h2")).toHaveTextContent("Work");
      expect(editor.querySelector("a")).toHaveAttribute(
        "href",
        "https://example.org",
      );
      const item = editor.querySelector("li strong");
      if (!item) throw Error("missing emphasis");
      item.textContent = "Reviewed";
      fireEvent.input(editor);
      const draft =
        "# Work\n• **Reviewed** checkout\n[Portfolio](https://example.org)";
      fireEvent.click(saveButton());
      await screen.findByText(en.workspace.draftSaved);
      expect(
        requests.find((x) => x.path.endsWith("/save"))?.body,
      ).toMatchObject({ draft });
      fireEvent.click(button(en.workspace.editSource));
      expect(screen.getByLabelText(en.workspace.editFirstDraft)).toHaveValue(
        draft,
      );
    } finally {
      if (previous) Object.defineProperty(document, "execCommand", previous);
      else Reflect.deleteProperty(document, "execCommand");
    }
  });
  it("formats selected text and toggles a heading", async () => {
    setup();
    await screen.findByRole("button", { name: "Email" });
    input(en.workspace.editFirstDraft, "My work");
    const editor = screen.getByLabelText<HTMLTextAreaElement>(
      en.workspace.editFirstDraft,
    );
    editor.setSelectionRange(3, 7);
    fireEvent.click(button(en.workspace.bold));
    expect(editor).toHaveValue("My **work**");
    editor.setSelectionRange(0, 0);
    fireEvent.click(button(en.workspace.heading));
    expect(editor).toHaveValue("# My **work**");
    fireEvent.click(button(en.workspace.heading));
    expect(editor).toHaveValue("My **work**");
  });
  it("adds optional prompts and local files to editable context without replacing existing text", async () => {
    const requests = setup();
    await screen.findByRole("button", { name: "Email" });
    fireEvent.click(screen.getByText(en.workspace.backgroundAndSourceMaterial, { selector: "summary" }));
    input(en.workspace.backgroundAndSourceMaterial, "Existing facts");
    fireEvent.click(button("+ Audience"));
    expect(screen.getByLabelText(en.workspace.backgroundAndSourceMaterial)).toHaveValue("Existing facts\n\nAudience: ");
    fireEvent.change(screen.getByLabelText(/Add a file/), { target: { files: [new File(["Local notes"], "notes.md", { type: "text/markdown" })] } });
    await screen.findByText(/Added notes.md/);
    expect(screen.getByLabelText(en.workspace.backgroundAndSourceMaterial)).toHaveValue("Existing facts\n\nAudience: \n\nLocal notes");
    input(en.workspace.writingBrief, "Write a note");
    fireEvent.click(button(en.workspace.research));
    fireEvent.click(button("Write two drafts"));
    await waitFor(() => expect(requests.find((x) => x.path.endsWith("/write"))?.body).toMatchObject({ context: "Existing facts\n\nAudience: \n\nLocal notes" }));
  });

  it("imports reader text and retains context when a file cannot be read", async () => {
    setup();
    await screen.findByRole("button", { name: "Email" });
    fireEvent.click(screen.getByText(en.workspace.backgroundAndSourceMaterial, { selector: "summary" }));
    vi.mocked(globalThis.fetch).mockImplementation((url) => {
      const path = url instanceof Request ? url.url : url.toString();
      if (path.includes("/formats/import")) return json({ text: "Extracted document" });
      if (path.endsWith("/situations")) return json([email]);
      if (path.endsWith("/runs?view=summary")) return json([]);
      return json(run());
    });
    fireEvent.change(screen.getByLabelText(/Add a file/), { target: { files: [new File(["pdf"], "sample.pdf")] } });
    await screen.findByText(/Added sample.pdf/);
    expect(screen.getByLabelText(en.workspace.backgroundAndSourceMaterial)).toHaveValue("Extracted document");
    fireEvent.change(screen.getByLabelText(/Add a file/), { target: { files: [new File(["bad"], "bad.rtf")] } });
    expect(await screen.findByText(/Choose a .txt/)).toBeVisible();
    expect(screen.getByLabelText(en.workspace.backgroundAndSourceMaterial)).toHaveValue("Extracted document");
  });

  it("preserves context on manual save and polls a local revision submitted with the keyboard", async () => {
    const requests = setup();
    fireEvent.click(await screen.findByRole("button", { name: "Email" }));
    input(en.workspace.writingBrief, "Revise my note");
    input(en.workspace.editFirstDraft, "Existing copy");
    input(en.workspace.backgroundAndSourceMaterial, "Signed on Monday");
    fireEvent.click(button(en.workspace.localOnly));
    expect(button(en.workspace.research)).toBeDisabled();
    fireEvent.click(button(en.workspace.completion));
    fireEvent.click(saveButton());
    await screen.findByText(en.workspace.draftSaved);
    expect(requests.find((x) => x.path.endsWith("/save"))?.body).toMatchObject({
      draft: "Existing copy",
      situation: "email",
      context: "Signed on Monday",
      localOnly: true,
      mode: "agent",
    });
    fireEvent.keyDown(screen.getByLabelText(en.workspace.writingBrief), {
      key: "Enter",
      ctrlKey: true,
    });
    await screen.findByText(en.workspace.draftsReady, {}, { timeout: 3000 });
    expect(screen.getByLabelText(en.workspace.editFirstDraft)).toHaveValue(
      "Draft one",
    );
    fireEvent.click(button(en.workspace.clearThisDraft));
    expect(screen.getByLabelText(en.workspace.editFirstDraft)).toHaveValue("");
    fireEvent.click(button(en.workspace.newPage));
    expect(screen.getByLabelText(en.workspace.writingBrief)).toHaveValue("");
  });
  it("opens reader tools, history and library without starting a generation", async () => {
    const requests = setup();
    await screen.findByRole("button", { name: "Email" });
    fireEvent.click(button(en.workspace.exportAndInspectionTools));
    expect(
      screen.getByRole("heading", { name: en.workspace.recipientView }),
    ).toBeInTheDocument();
    fireEvent.click(button(en.workspace.closePanel));
    fireEvent.click(button(en.workspace.draftHistory));
    fireEvent.click(button(en.workspace.closePanel));
    fireEvent.click(button(en.workspace.autoSelect));
    fireEvent.click(button(/Email A client note/));
    expect(screen.getByRole("heading", { name: "Email" })).toBeInTheDocument();
    expect(requests.every((x) => !x.body)).toBe(true);
  });
});

describe("Run recovery", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });
  const click = (name: string | RegExp) =>
    fireEvent.click(screen.getByRole("button", { name }));
  const brief = () =>
    fireEvent.change(screen.getByLabelText(en.workspace.writingBrief), {
      target: { value: "Revise my letter" },
    });
  it("restores a failed draft and a previous preview without losing draft content", async () => {
    const preview = run({
      id: "p",
      request: { message: "Source preview", preview: true },
      situation: { title: "Test situation" },
      guidance: ["Lead with the result"],
      sources: ["Public evidence"],
      model: "local-model",
    });
    const failed = run({
      status: "failed",
      error: "Model unavailable",
      request: {
        message: "Old brief",
        draft: "Recover this text",
        localOnly: true,
      },
      drafts: undefined,
    });
    vi.spyOn(globalThis, "fetch").mockImplementation((input) =>
      json(
        (input instanceof Request ? input.url : input.toString()).endsWith(
          "/runs?view=summary",
        )
          ? [preview, failed]
          : [],
      ),
    );
    renderWithProviders(<WritingStudioPage />);
    click(en.workspace.openHistory);
    fireEvent.click(await screen.findByRole("button", { name: /Old brief/ }));
    expect(screen.getByRole("alert")).toHaveTextContent(/Model unavailable/);
    expect(screen.getByLabelText(en.workspace.editFirstDraft)).toHaveValue(
      "Recover this text",
    );
    click(en.workspace.dismiss);
    click(en.workspace.openHistory);
    click(/Source preview/);
    expect(screen.getByText(/Public evidence/)).toBeVisible();
    expect(screen.getByText(/local-model/)).toBeVisible();
    expect(screen.getByLabelText(en.workspace.editFirstDraft)).toHaveValue(
      "Recover this text",
    );
    click(en.workspace.editSituation);
    expect(
      screen.getByRole("button", { name: en.workspace.createASituation }),
    ).toBeEnabled();
  });
  it("keeps an edit available through request errors and allows retry", async () => {
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockRejectedValue(new Error("Library offline"));
    renderWithProviders(<WritingStudioPage />);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /Library offline/,
    );
    fireEvent.click(saveButton());
    expect(screen.getByRole("alert")).toHaveTextContent(/Add some text/);
    brief();
    fireEvent.change(screen.getByLabelText(en.workspace.editFirstDraft), {
      target: { value: "Keep it" },
    });
    fetch.mockRejectedValue(new Error("Operation offline"));
    click(en.workspace.research);
    expect(
      screen.getByRole("button", { name: en.workspace.localOnly }),
    ).toBeEnabled();
    click(en.workspace.writeTwo);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /Operation offline/,
    );
    click(en.workspace.previewGuidance);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /Operation offline/,
    );
    fireEvent.click(saveButton());
    expect(await screen.findByRole("alert")).toHaveTextContent(
      /Operation offline/,
    );
    expect(screen.getByLabelText(en.workspace.editFirstDraft)).toHaveValue(
      "Keep it",
    );
  });
  it("reports an interrupted generation and an unavailable guidance run", async () => {
    const fetch = vi
      .spyOn(globalThis, "fetch")
      .mockImplementation(() => json([]));
    renderWithProviders(<WritingStudioPage />);
    brief();
    fetch
      .mockImplementationOnce(() => json(run({ status: "queued" })))
      .mockImplementationOnce(() =>
        json(run({ status: "failed", error: "Interrupted by restart" })),
      );
    click(en.workspace.research);
    click(en.workspace.writeTwo);
    expect(
      await screen.findByRole("alert", {}, { timeout: 3000 }),
    ).toHaveTextContent(/Interrupted by restart/);
    fetch
      .mockImplementationOnce(() => json(run({ status: "queued" })))
      .mockRejectedValueOnce(new Error("Cannot check preview"));
    click(en.workspace.previewGuidance);
    expect(
      await screen.findByRole("alert", {}, { timeout: 3000 }),
    ).toHaveTextContent(/Cannot check preview/);
  });
});

function saveButton() {
  const [save] = screen.getAllByRole("button", {
    name: en.workspace.saveDraft,
  });
  if (!save) throw new Error("Missing save button");
  return save;
}
