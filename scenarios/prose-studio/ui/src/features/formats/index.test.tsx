import { renderWithProviders } from "../../test-utils";
import { beforeEach as beforeWorkspaceTest } from "vitest";
import { setLocale } from "../../i18n";
import en from "../../i18n/locales/en.json";
beforeWorkspaceTest(async () => {
  await setLocale("en");
});

import { fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { uploadFile } from "../../api/client";
import { Formats } from "./index";

vi.mock("../../api/client", () => ({ uploadFile: vi.fn() }));

const fetchMock = vi.fn();
let objectURLSequence = 0;
const createObjectURL = vi.fn<(blob: Blob) => string>(
  () => `blob:document-${++objectURLSequence}`,
);
const revokeObjectURL = vi.fn();

describe("Formats", () => {
  beforeEach(() => {
    vi.mocked(uploadFile).mockReset();
    fetchMock.mockReset();
    fetchMock.mockImplementation(() =>
      Promise.resolve(new Response(new Blob(["%PDF-1.4"]), { status: 200 })),
    );
    vi.stubGlobal("fetch", fetchMock);
    vi.stubGlobal("URL", {
      ...URL,
      createObjectURL,
      revokeObjectURL,
    });
    createObjectURL.mockClear();
    revokeObjectURL.mockClear();
    objectURLSequence = 0;
  });

  it("reviews Word header and footer content before replacing the draft", async () => {
    const onChange = vi.fn();
    vi.mocked(uploadFile).mockResolvedValueOnce(
      Response.json({
        text: "Experience",
        header: "Jordan Lee",
        footer: "Page 1",
      }),
    );
    renderWithProviders(
      <Formats text="Original" situation="resume" onChange={onChange} />,
    );
    fireEvent.change(screen.getByLabelText(en.workspace.importPdfOrDocx), {
      target: { files: [new File(["word"], "resume.docx")] },
    });
    const preview = await screen.findByLabelText(en.workspace.wordMargins);
    expect(preview).toHaveValue("Jordan Lee\n\nExperience\n\nPage 1");
    expect(onChange).not.toHaveBeenCalled();
    fireEvent.change(preview, { target: { value: "Jordan Lee\nExperience" } });
    fireEvent.click(screen.getByRole("button", { name: en.workspace.useScan }));
    expect(onChange).toHaveBeenCalledWith("Jordan Lee\nExperience");
  });

  it("reviews the exported bytes, reuses the checked file, and invalidates stale results", async () => {
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});
    vi.mocked(uploadFile)
      .mockResolvedValueOnce(
        Response.json({
          text: "Word extraction",
          draftComparison: {
            matches: false,
            position: 1,
            draft: "Morgan",
            reader: "Word",
          },
        }),
      )
      .mockResolvedValueOnce(
        Response.json({
          text: "PDF extraction",
          draftComparison: { matches: true },
        }),
      );
    const { rerender } = renderWithProviders(
      <Formats text="**Morgan**" situation="resume" onChange={vi.fn()} />,
    );
    expect(screen.getByLabelText(en.workspace.layout)).toHaveValue("resume");
    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.checkWord }),
    );
    expect(await screen.findByText(/Word extraction/)).toBeInTheDocument();
    expect(screen.getByText(en.workspace.inDraft)).toBeInTheDocument();
    expect(vi.mocked(uploadFile).mock.lastCall?.[1].get("draft")).toBe(
      "**Morgan**",
    );
    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.exportDocx }),
    );
    await waitFor(() => expect(click).toHaveBeenCalledTimes(1));
    expect(
      fetchMock.mock.calls.filter(([url]) =>
        String(url).includes("/formats/export"),
      ),
    ).toHaveLength(1);
    await screen.findByTitle(en.workspace.renderedDocumentPreview);
    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.checkPDF }),
    );
    expect(await screen.findByText(/PDF extraction/)).toBeInTheDocument();
    expect(screen.getByText(en.workspace.visibleMatch)).toBeInTheDocument();
    expect(screen.queryByText(en.workspace.inDraft)).toBeNull();
    expect(uploadFile).toHaveBeenCalledWith(
      "/formats/import?view=reader",
      expect.any(FormData),
    );
    expect(
      fetchMock.mock.calls.filter(([url]) =>
        String(url).includes("/formats/export"),
      ),
    ).toHaveLength(1);
    rerender(
      <Formats text="New draft" situation="resume" onChange={vi.fn()} />,
    );
    expect(screen.queryByText(/PDF extraction/)).not.toBeInTheDocument();
    click.mockRestore();
  });
  it("edits text and imports a file through the API client, updating the title", async () => {
    const onChange = vi.fn();
    vi.mocked(uploadFile).mockResolvedValue(
      new Response(JSON.stringify({ text: "Imported resume" }), {
        status: 200,
      }),
    );
    renderWithProviders(<Formats text="Starting copy" onChange={onChange} />);

    fireEvent.change(screen.getByLabelText(en.workspace.editableText), {
      target: { value: "Edited copy" },
    });
    expect(onChange).toHaveBeenCalledWith("Edited copy");
    fireEvent.change(screen.getByLabelText(en.workspace.importPdfOrDocx), {
      target: { files: [new File(["sample"], "resume.docx")] },
    });
    await waitFor(() =>
      expect(onChange).toHaveBeenLastCalledWith("Imported resume"),
    );
    expect(uploadFile).toHaveBeenCalledWith(
      "/formats/import",
      expect.any(FormData),
    );
    expect(screen.getByLabelText(en.workspace.documentTitle)).toHaveValue(
      "resume",
    );
  });

  it("keeps OCR separate until corrected and accepted", async () => {
    const change = vi.fn();
    vi.mocked(uploadFile).mockImplementation(() =>
      Promise.resolve(
        new Response(JSON.stringify({ text: "J0rdan", method: "ocr" })),
      ),
    );
    renderWithProviders(<Formats text="Original" onChange={change} />);
    const upload = () =>
      fireEvent.change(screen.getByLabelText(en.workspace.readScan), {
        target: { files: [new File(["scan"], "Jordan.pdf")] },
      });
    upload();
    expect(await screen.findByLabelText(en.workspace.scanText)).toHaveValue(
      "J0rdan",
    );
    expect(uploadFile).toHaveBeenCalledWith(
      "/formats/import?ocr=1",
      expect.any(FormData),
    );
    fireEvent.click(screen.getByText(en.workspace.cancel));
    expect(change).not.toHaveBeenCalled();
    upload();
    fireEvent.change(await screen.findByLabelText(en.workspace.scanText), {
      target: { value: "Jordan" },
    });
    expect(change).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText(en.workspace.useScan));
    expect(change).toHaveBeenCalledWith("Jordan");
    expect(screen.queryByLabelText(en.workspace.scanText)).toBeNull();
  });

  it("imports Markdown and legacy DOC through the shared reader", async () => {
    const onChange = vi.fn();
    vi.mocked(uploadFile)
      .mockResolvedValueOnce(Response.json({ text: "Markdown body" }))
      .mockResolvedValueOnce(Response.json({ text: "Legacy body" }));
    renderWithProviders(<Formats text="" onChange={onChange} />);
    const picker = screen.getByLabelText(en.workspace.importPdfOrDocx);
    expect(picker).toHaveAttribute(
      "accept",
      expect.stringContaining(".doc"),
    );
    expect(picker).toHaveAttribute(
      "accept",
      expect.stringContaining(".md"),
    );
    fireEvent.change(picker, {
      target: { files: [new File(["# Title"], "notes.md")] },
    });
    await waitFor(() =>
      expect(onChange).toHaveBeenLastCalledWith("Markdown body"),
    );
    fireEvent.change(picker, {
      target: { files: [new File(["doc"], "resume.doc")] },
    });
    await waitFor(() =>
      expect(onChange).toHaveBeenLastCalledWith("Legacy body"),
    );
    expect(uploadFile).toHaveBeenCalledWith(
      "/formats/import",
      expect.any(FormData),
    );
  });

  it("ignores an empty file selection", () => {
    renderWithProviders(<Formats text="" onChange={vi.fn()} />);
    fireEvent.change(screen.getByLabelText(en.workspace.importPdfOrDocx), {
      target: { files: [] },
    });
    expect(uploadFile).not.toHaveBeenCalled();
  });

  it("shows import response and thrown errors and clears the busy state", async () => {
    vi.mocked(uploadFile).mockResolvedValue(
      new Response("Unsupported file", { status: 422 }),
    );
    const { rerender } = renderWithProviders(
      <Formats text="" onChange={vi.fn()} />,
    );
    fireEvent.change(screen.getByLabelText(en.workspace.importPdfOrDocx), {
      target: { files: [new File(["x"], "bad.pdf")] },
    });
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Unsupported file",
    );
    await waitFor(() =>
      expect(screen.queryByRole("status")).not.toBeInTheDocument(),
    );

    vi.mocked(uploadFile).mockRejectedValueOnce(
      new Error("Network unavailable"),
    );
    rerender(<Formats text="" onChange={vi.fn()} />);
    fireEvent.change(screen.getByLabelText(en.workspace.importPdfOrDocx), {
      target: { files: [new File(["x"], "retry.docx")] },
    });
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Network unavailable",
    );
  });

  it("renders a PDF preview, updates it for text and layout changes, and revokes preview URLs", async () => {
    const { unmount } = renderWithProviders(
      <Formats text="First draft" onChange={vi.fn()} />,
    );
    const frame = await screen.findByTitle(
      en.workspace.renderedDocumentPreview,
    );
    expect(frame).toHaveAttribute("src", "blob:document-1");
    const firstRequest = fetchMock.mock.calls.find(([url]) =>
      String(url).includes("/formats/preview"),
    );
    expect(firstRequest?.[1]).toMatchObject({ method: "POST" });
    expect(JSON.parse(firstRequest?.[1]?.body as string)).toMatchObject({
      text: "First draft",
      style: "general",
      title: "Document",
    });

    fireEvent.change(screen.getByLabelText(en.workspace.editableText), {
      target: { value: "Revised draft" },
    });
    fireEvent.change(screen.getByLabelText(en.workspace.layout), {
      target: { value: "resume" },
    });
    await waitFor(() =>
      expect(
        fetchMock.mock.calls.filter(([url]) =>
          String(url).includes("/formats/preview"),
        ).length,
      ).toBeGreaterThan(1),
    );
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:document-1");
    unmount();
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:document-2");
  });

  it("shows a preview rendering error and the empty-text placeholder", async () => {
    fetchMock.mockRejectedValueOnce(new Error("Preview service offline"));
    const { rerender } = renderWithProviders(
      <Formats text="Needs preview" onChange={vi.fn()} />,
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Preview service offline",
    );
    rerender(<Formats text="" onChange={vi.fn()} />);
    expect(
      screen.queryByTitle(en.workspace.renderedDocumentPreview),
    ).not.toBeInTheDocument();
    expect(
      screen.getByLabelText(en.workspace.editableText),
    ).toBeInTheDocument();
  });

  it("exports PDF and DOCX using the selected layout and revokes download URLs", async () => {
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});
    renderWithProviders(<Formats text="Resume content" onChange={vi.fn()} />);
    fireEvent.change(screen.getByLabelText(en.workspace.documentTitle), {
      target: { value: "My Resume" },
    });
    fireEvent.change(screen.getByLabelText(en.workspace.layout), {
      target: { value: "resume" },
    });
    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.exportPdf }),
    );
    await waitFor(() => expect(click).toHaveBeenCalledTimes(1));
    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.exportDocx }),
    );
    await waitFor(() => expect(click).toHaveBeenCalledTimes(2));

    expect(
      fetchMock.mock.calls.map(([url, init]) => [
        String(url).split("/formats/")[1],
        JSON.parse(init?.body as string),
      ]),
    ).toEqual([
      [
        "preview",
        { text: "Resume content", style: "resume", title: "My Resume" },
      ],
      [
        "export",
        {
          text: "Resume content",
          format: "docx",
          style: "resume",
          title: "My Resume",
        },
      ],
    ]);
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:document-2");
    expect(revokeObjectURL).not.toHaveBeenCalledWith("blob:document-1");
    click.mockRestore();
  });

  it("downloads the in-flight preview without starting another conversion", async () => {
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});
    let finish: (value: Response) => void = () => {};
    fetchMock.mockReturnValueOnce(
      new Promise<Response>((resolve) => {
        finish = resolve;
      }),
    );
    renderWithProviders(<Formats text="Taylor" onChange={vi.fn()} />);
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1));
    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.exportPdf }),
    );
    expect(click).not.toHaveBeenCalled();
    finish(new Response("pdf content"));
    await waitFor(() => expect(click).toHaveBeenCalledTimes(1));
    expect(fetchMock).toHaveBeenCalledTimes(1);
    const blobs = createObjectURL.mock.calls.slice(-2);
    expect(blobs[0]?.[0]).toBe(blobs[1]?.[0]);
    click.mockRestore();
  });

  it("shows export response and thrown errors", async () => {
    const click = vi
      .spyOn(HTMLAnchorElement.prototype, "click")
      .mockImplementation(() => {});
    fetchMock.mockResolvedValueOnce(
      new Response("Cannot export", { status: 500 }),
    );
    const { rerender } = renderWithProviders(
      <Formats text="draft" onChange={vi.fn()} />,
    );
    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.exportPdf }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent("Cannot export");
    await waitFor(() =>
      expect(screen.queryByRole("status")).not.toBeInTheDocument(),
    );

    fetchMock.mockRejectedValueOnce(new Error("Network unavailable"));
    rerender(<Formats text="draft" onChange={vi.fn()} />);
    fireEvent.click(
      screen.getByRole("button", { name: en.workspace.exportDocx }),
    );
    expect(await screen.findByRole("alert")).toHaveTextContent(
      "Network unavailable",
    );
    expect(click).not.toHaveBeenCalled();
    click.mockRestore();
  });

  it("offers resume and general layouts with both export formats", () => {
    renderWithProviders(<Formats text="" onChange={vi.fn()} />);
    expect(
      screen.getByRole("option", { name: en.workspace.professionalResume }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("option", { name: en.workspace.generalDocument }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: en.workspace.exportPdf }),
    ).toBeInTheDocument();
    expect(
      screen.getByRole("button", { name: en.workspace.exportDocx }),
    ).toBeInTheDocument();
  });
});
