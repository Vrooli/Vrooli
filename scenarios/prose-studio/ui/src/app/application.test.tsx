import { transferableAbortController } from "node:util";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { JobReadinessPage } from "../pages/JobReadinessPage";
import { TestAppRouter } from "./routes";
import { setLocale } from "../i18n";
import en from "../i18n/locales/en.json";
import { renderWithProviders } from "../test-utils";
const w = en.workspace;
describe("Job writing routes", () => {
  beforeEach(async () => {
    // React Router uses Node’s Request here, which needs a matching signal.
    vi.stubGlobal("AbortController", transferableAbortController().constructor);
    await setLocale("en");
  });
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });
  const load = (path: string) => {
    const posts: string[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation((input, init) => {
      const url = input instanceof Request ? input.url : String(input);
      if (init?.method && init.method !== "GET") posts.push(url);
      const draft = {
        id: "copy",
        opening_id: "job",
        fact_ids: ["result"],
        content: "Tested checkout.",
      };
      const data = url.endsWith("/openings")
        ? {
            openings: [
              {
                id: "job",
                title: "Analyst",
                company: "Studio",
                description: "Go and SQL",
              },
            ],
          }
        : url.endsWith("/resumes")
          ? { resumes: [draft, { ...draft, id: "lost", opening_id: "gone" }] }
          : url.endsWith("/cover-letters")
            ? { cover_letters: [draft] }
            : url.endsWith("/facts")
              ? {
                  facts: [
                    {
                      id: "result",
                      label: "Checkout",
                      content: "Tested checkout.",
                    },
                  ],
                }
              : [];
      return Promise.resolve(Response.json(data));
    });
    renderWithProviders(<TestAppRouter initialEntries={[path]} />, {
      withoutRouter: true,
    });
    return posts;
  };
  it("starts a second document from the saved evidence without copying the first draft", async () => {
    const writes: Record<string, unknown>[] = [];
    const material = {
      opening: { id: "job", title: "Analyst", company: "Studio" },
      facts: [{ id: "result", label: "Checkout", content: "Tested forms." }],
    };
    vi.spyOn(globalThis, "fetch").mockImplementation((input, init) => {
      const url = input instanceof Request ? input.url : String(input);
      if (url.endsWith("/runs/original"))
        return Promise.resolve(
          Response.json({
            id: "original",
            status: "done",
            drafts: ["My private letter"],
            request: { message: "first", context: "Private notes" },
            material,
          }),
        );
      if (url.endsWith("/studio/write")) {
        if (typeof init?.body !== "string")
          throw new Error("expected JSON request");
        const body = JSON.parse(init.body) as Record<string, unknown>;
        writes.push(body);
        return Promise.resolve(
          Response.json({
            id: "new",
            status: "done",
            request: body,
            material,
            drafts: ["New draft"],
          }),
        );
      }
      return Promise.resolve(Response.json([]));
    });
    renderWithProviders(
      <TestAppRouter initialEntries={["/write/resume/run/original"]} />,
      { withoutRouter: true },
    );
    const brief = await screen.findByLabelText(w.writingBrief);
    expect(brief).toHaveValue(w.resumeBrief);
    expect(screen.getByLabelText(w.editFirstDraft)).toHaveValue("");
    expect(screen.getByRole("button", { name: w.localOnly })).toBeDisabled();
    expect(writes).toHaveLength(0);
    fireEvent.click(screen.getByText(/Saved job evidence/));
    expect(screen.getByText(/Tested forms/)).toBeVisible();
    fireEvent.keyDown(brief, { key: "Enter", ctrlKey: true });
    const link = await screen.findByRole("link", { name: w.startLetter });
    expect(link).toHaveAttribute("href", "/write/cover-letter/run/new");
    expect(writes).toHaveLength(1);
    expect(writes[0]).toMatchObject({
      situation: "resume",
      materialFrom: "original",
      localOnly: true,
      research: false,
    });
    for (const field of ["draft", "openingId", "factIds", "context", "voice"])
      expect(writes[0]).not.toHaveProperty(field);
  });
  it.each(["resume", "cover-letter"])(
    "loads a private editable %s with the original evidence",
    async (kind) => {
      const posts = load("/write/" + kind + "/draft/copy");
      expect(await screen.findByLabelText(w.editFirstDraft)).toHaveValue(
        "Tested checkout.",
      );
      expect(screen.getByRole("button", { name: w.localOnly })).toHaveAttribute(
        "aria-pressed",
        "true",
      );
      fireEvent.click(screen.getByText(w.savedMaterial, { exact: false }));
      expect(await screen.findByLabelText(w.selectedOpening)).toHaveValue(
        "job",
      );
      expect(
        await screen.findByRole("checkbox", { name: /Checkout/ }),
      ).toBeChecked();
      expect(posts).toEqual([]);
    },
  );
  it("prepares the opening without an automatic write", async () => {
    const posts = load("/write/cover-letter/opening/job");
    expect(await screen.findByLabelText(w.writingBrief)).toHaveValue(
      w.letterBrief,
    );
    expect(screen.getByText(/Analyst · Studio/)).toBeVisible();
    expect(posts).toEqual([]);
    fireEvent.click(screen.getByRole("button", { name: w.newPage }));
    await waitFor(() =>
      expect(screen.getByLabelText(w.writingBrief)).toHaveValue(""),
    );
  });
  it("opens a saved letter without evidence and exposes only its ID in the link", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = input instanceof Request ? input.url : String(input);
      const data = url.endsWith("/cover-letters")
        ? {
            cover_letters: [
              { id: "letter-id", title: "My letter", content: "Private text" },
            ],
          }
        : { resumes: [], facts: [], openings: [] };
      return Promise.resolve(Response.json(data));
    });
    renderWithProviders(<JobReadinessPage />);
    fireEvent.click(
      await screen.findByRole("button", { name: /cover letters/i }),
    );
    const link = await screen.findByRole("link", { name: w.openCopy });
    expect(link).toHaveAttribute("href", "/write/cover-letter/draft/letter-id");
    expect(screen.getByText(/Evidence attached: 0/)).toBeVisible();
  });
  it("stops when a saved opening is unavailable", async () => {
    const posts = load("/write/resume/draft/lost");
    expect(await screen.findByRole("alert")).toHaveTextContent(
      w.applicationUnavailable,
    );
    expect(screen.queryByLabelText(w.writingBrief)).toBeNull();
    expect(posts).toEqual([]);
  });
});
