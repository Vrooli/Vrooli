import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup as rtlCleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { setLocale, i18n } from "../i18n";
import { strings } from "../consts/strings";
import { renderWithProviders } from "../test-utils";
import { VariationPage } from "./VariationPage";
import { DocumentPage } from "./DocumentPage";
import { DeclarationsPage } from "./DeclarationsPage";

const translate = i18n.t as unknown as (
  key: string,
  vars?: Record<string, unknown>,
) => string;
const copy = (key: string, vars?: Record<string, unknown>): string =>
  translate(key, vars);
const mounted: Array<{ unmount: () => void }> = [];
const render = (...args: Parameters<typeof renderWithProviders>) => {
  const view = renderWithProviders(...args);
  mounted.push(view);
  return view;
};
const cleanup = () => {
  for (const view of mounted.splice(0)) view.unmount();
  rtlCleanup();
};

beforeEach(async () => {
  await setLocale("en");
});

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe("operator surface localized states", () => {
  it("localizes missing generation prerequisites and in-flight reasons in rendered interactions [REQ:PS-P0-029]", async () => {
    render(<VariationPage />);
    const profileInput = screen.getByLabelText(
      copy(strings.studioTools.profile),
    );
    const subjectInput = screen.getByLabelText(
      copy(strings.studioTools.subject),
    );
    const generate = screen.getByRole("button", {
      name: copy(strings.studioTools.generate),
    });
    expect(generate).toBeDisabled();

    fireEvent.change(profileInput, { target: { value: "" } });
    fireEvent.change(subjectInput, { target: { value: "A subject" } });
    expect(generate).toBeDisabled();
    expect(generate).toHaveAttribute(
      "title",
      copy(strings.studioTools.enterProfileBeforeGenerating),
    );
    expect(
      screen.getByText(
        copy(strings.studioTools.enterProfileBeforeGenerating),
      ),
    ).toBeVisible();

    fireEvent.change(profileInput, {
      target: { value: "prose-studio/human-voice" },
    });
    fireEvent.change(subjectInput, { target: { value: "" } });
    expect(generate).toBeDisabled();
    expect(
      screen.getByText(copy(strings.studioTools.enterSubjectBeforeGenerating)),
    ).toBeVisible();

    let resolveGenerate: (value: Response) => void = () => {};
    vi.spyOn(globalThis, "fetch").mockReturnValueOnce(
      new Promise<Response>((resolve) => {
        resolveGenerate = resolve;
      }),
    );
    fireEvent.change(subjectInput, { target: { value: "A subject" } });
    fireEvent.click(generate);
    expect(
      screen.getAllByText(
        copy(strings.studioTools.generatingAMeasuredCandidateSet),
      ),
    ).not.toHaveLength(0);
    expect(generate).toBeDisabled();
    expect(generate).toHaveAttribute(
      "title",
      copy(strings.studioTools.generatingAMeasuredCandidateSet),
    );
    resolveGenerate(
      new Response(
        JSON.stringify({ session: { id: "s" }, round: {}, candidates: [] }),
        { status: 200 },
      ),
    );
    await waitFor(() => expect(generate).toBeEnabled());
  });

  it("localizes assembly progress reasons in rendered document interactions [REQ:PS-P0-029]", async () => {
    let resolveAssemble: (value: Response) => void = () => {};
    vi.spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            document: { id: "doc-1", outline: [], assembled_text: "" },
          }),
          { status: 200 },
        ),
      )
      .mockReturnValueOnce(
        new Promise<Response>((resolve) => {
          resolveAssemble = resolve;
        }),
      );
    render(<DocumentPage />);
    fireEvent.change(
      screen.getByLabelText(copy(strings.studioTools.title)),
      { target: { value: "A document" } },
    );
    fireEvent.click(
      screen.getByRole("button", {
        name: copy(strings.studioTools.createDocument),
      }),
    );
    const assemble = await screen.findByRole("button", {
      name: copy(strings.studioTools.assemble),
    });
    fireEvent.click(assemble);
    expect(assemble).toBeDisabled();
    expect(assemble).toHaveAttribute(
      "title",
      copy(strings.studioTools.assemblyIsRunning),
    );
    expect(
      screen.getByText(copy(strings.studioTools.assemblyIsRunning)),
    ).toBeVisible();
    resolveAssemble(
      new Response(
        JSON.stringify({
          document: { id: "doc-1", outline: [], assembled_text: "Assembled." },
        }),
        { status: 200 },
      ),
    );
    expect(
      await screen.findByRole("button", {
        name: copy(strings.studioTools.reAssemble),
      }),
    ).toBeEnabled();
  });

  it("renders localized disabled reasons after switching locale [REQ:PS-P0-029]", async () => {
    await setLocale("ja");
    const fetchMock = vi.spyOn(globalThis, "fetch").mockReturnValueOnce(
      new Promise<Response>(() => {}),
    );
    render(<VariationPage />);
    expect(
      screen.getByText(
        copy(strings.studioTools.enterSubjectBeforeGenerating),
      ),
    ).toBeVisible();
    fireEvent.change(
      screen.getByLabelText(copy(strings.studioTools.subject)),
      { target: { value: "題材" } },
    );
    fireEvent.click(
      screen.getByRole("button", {
        name: copy(strings.studioTools.generate),
      }),
    );
    expect(
      screen.getAllByText(
        copy(strings.studioTools.generatingAMeasuredCandidateSet),
      ),
    ).not.toHaveLength(0);
    expect(fetchMock).toHaveBeenCalledTimes(1);
  });

  it("renders real loading error and retry states on the declaration registry [REQ:PS-P0-029]", async () => {
    let resolveFirst: (value: Response) => void = () => {};
    const pending = new Promise<Response>((resolve) => {
      resolveFirst = resolve;
    });
    const fetchMock = vi.spyOn(globalThis, "fetch").mockReturnValueOnce(pending);
    render(<DeclarationsPage />);
    expect(screen.getByRole("status")).toHaveTextContent(
      copy(strings.studioTools.checkingDeclarationFiles),
    );
    resolveFirst(new Response("[]", { status: 200 }));
    await waitFor(() =>
      expect(
        screen.getByText(copy(strings.studioTools.declarationScanComplete)),
      ).toBeVisible(),
    );

    fetchMock.mockRejectedValueOnce(new Error("validation offline"));
    fireEvent.click(
      screen.getByRole("button", { name: copy(strings.studioTools.reindexFiles) }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      copy(strings.studioTools.declarationValidationFailed),
    );
    fetchMock.mockResolvedValueOnce(new Response("[]", { status: 200 }));
    fireEvent.click(
      screen.getByRole("button", {
        name: copy(strings.studioTools.retryValidation),
      }),
    );
    await waitFor(() =>
      expect(
        screen.getByText(copy(strings.studioTools.declarationScanComplete)),
      ).toBeVisible(),
    );
  });

  it("shows document assembly errors without losing the workspace [REQ:PS-P0-029]", async () => {
    vi.spyOn(globalThis, "fetch")
      .mockResolvedValueOnce(
        new Response(
          JSON.stringify({
            document: { id: "doc-1", outline: [{ intent: "Opening", summary: "Hook", target_words: 100 }], assembled_text: "" },
          }),
          { status: 200 },
        ),
      )
      .mockRejectedValueOnce(new Error("assembly unavailable"));
    render(<DocumentPage />);
    fireEvent.change(
      screen.getByLabelText(copy(strings.studioTools.title)),
      { target: { value: "A document" } },
    );
    fireEvent.click(
      screen.getByRole("button", {
        name: copy(strings.studioTools.createDocument),
      }),
    );
    const assemble = await screen.findByRole("button", {
      name: copy(strings.studioTools.assemble),
    });
    fireEvent.click(assemble);
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "assembly unavailable",
    );
  });
});
