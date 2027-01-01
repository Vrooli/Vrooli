import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { i18n } from "../../i18n";
import { open, requests } from "../../test-utils/library";
import {
  maxProjectFileBytes,
  parseProjectFile,
  serializeProjectFile,
  type ProjectFile,
} from "./projectFile";

const copy = () => ({
  download: i18n.t(strings.studioShelf.projectFileDownload),
  details: i18n.t(strings.studioShelf.projectFileDetails),
  error: i18n.t(strings.studioShelf.projectFileExportError),
});

const savedProject = {
  id: "volume",
  title: "Frost",
  generation: 3,
  format: "Chapter",
  status: "changed",
  artwork: "book:1:1",
  matchedPieceId: "second",
  words: 12,
  pieces: [
    {
      id: "first",
      projectId: "volume",
      generation: 8,
      title: "Quarry",
      format: "Chapter",
      status: "reviewed",
      words: 4,
      cut: false,
    },
    {
      id: "second",
      projectId: "volume",
      generation: 11,
      title: "Tunnel",
      format: "Chapter",
      status: "changed",
      words: 2,
      cut: false,
    },
    {
      id: "aside",
      projectId: "volume",
      generation: 5,
      title: "Aside",
      format: "Chapter",
      status: "reviewed",
      words: 1,
      cut: true,
    },
  ],
};

const unicodeText = "  First line — café\n\nSecond paragraph.\t\n";

function captureDownload() {
  let blob: Blob | undefined;
  vi.stubGlobal(
    "URL",
    class extends URL {
      static createObjectURL = (value: Blob) => {
        blob = value;
        return "blob:project";
      };
      static revokeObjectURL = vi.fn();
    },
  );
  const click = vi
    .spyOn(HTMLAnchorElement.prototype, "click")
    .mockImplementation(() => {});
  return { click, blob: () => blob };
}

function readBlob(blob: Blob) {
  return new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () =>
      resolve(typeof reader.result === "string" ? reader.result : "");
    reader.onerror = () => reject(reader.error ?? new Error("read failed"));
    reader.readAsText(blob);
  });
}

afterEach(() => {
  vi.restoreAllMocks();
});

describe("project file contract", () => {
  it("round-trips the exact text and only the portable fields", () => {
    const file: ProjectFile = {
      schema: "prose-studio/project-v1",
      title: "Frost",
      format: "Chapter",
      artwork: "book:1:1",
      pieces: [
        {
          title: "Quarry",
          format: "Chapter",
          text: unicodeText,
          brief: "Keep the description.",
          source: "Notebook",
        },
      ],
    };
    const raw = serializeProjectFile(file);
    const parsed = parseProjectFile(raw);
    expect(parsed).toEqual(file);
    expect(parsed.pieces[0]?.text).toBe(unicodeText);
    expect(JSON.parse(raw)).toEqual(file);
  });

  it("rejects malformed, extended, and mistyped files", () => {
    const bad = [
      "{",
      JSON.stringify({ ...savedProject }),
      JSON.stringify({
        schema: "prose-studio/project-v1",
        title: "Frost",
        format: "Chapter",
        pieces: [],
        extra: true,
      }),
      JSON.stringify({
        schema: "prose-studio/project-v1",
        title: "Frost",
        format: "Chapter",
        pieces: [{ title: "A", format: "Chapter", text: "x", notes: [] }],
      }),
      JSON.stringify({
        schema: "prose-studio/project-v1",
        title: "Frost",
        format: "Chapter",
        pieces: [{ title: "A", format: "Chapter", text: 4 }],
      }),
    ];
    for (const raw of bad) {
      expect(() => parseProjectFile(raw)).toThrow(Error);
    }
    expect(maxProjectFileBytes).toBeGreaterThan(0);
  });

  it("validates on serialization without fabricating optional fields", () => {
    expect(() =>
      serializeProjectFile({
        schema: "prose-studio/project-v1",
        title: "Frost",
        format: "Chapter",
        pieces: [{ title: "A", format: "Chapter", text: "x", extra: 1 }],
      } as unknown as ProjectFile),
    ).toThrow(Error);
    const raw = serializeProjectFile({
      schema: "prose-studio/project-v1",
      title: "Frost",
      format: "Chapter",
      pieces: [{ title: "A", format: "Chapter", text: "x" }],
    });
    expect(JSON.parse(raw)).toEqual({
      schema: "prose-studio/project-v1",
      title: "Frost",
      format: "Chapter",
      pieces: [{ title: "A", format: "Chapter", text: "x" }],
    });
  });
});

describe("download project disclosure", () => {
  it("shows privacy text before an explicit click and exports active pieces in order", async () => {
    const c = copy();
    const { click, blob } = captureDownload();
    open("/projects/volume", (path) => {
      if (path.endsWith("/volume")) return Response.json(savedProject);
      if (path.endsWith("/pieces/first"))
        return Response.json({
          ...savedProject.pieces[0],
          text: unicodeText,
          brief: "Keep the description.",
          source: "Notebook",
          voice: "Private voice",
          notes: [{ text: "Private" }],
          headId: "secret",
        });
      if (path.endsWith("/pieces/second"))
        return Response.json({
          ...savedProject.pieces[1],
          text: "One crossing.",
          notes: [{ text: "Private" }],
          headId: "secret",
        });
      return undefined;
    });

    const summary = await screen.findByText(c.download, { selector: "summary" });
    fireEvent.click(summary);
    expect(screen.getByText(c.details)).toBeInTheDocument();
    expect(requests.some((r) => r.url.pathname.includes("/pieces/"))).toBe(
      false,
    );
    expect(click).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: c.download }));
    await waitFor(() => expect(click).toHaveBeenCalledTimes(1));
    expect(click.mock.instances[0]).toHaveProperty(
      "download",
      "Frost.prose.json",
    );
    expect(click.mock.instances[0]).toHaveProperty("href", "blob:project");

    const raw = await readBlob(blob()!);
    const parsed = parseProjectFile(raw);
    expect(parsed).toEqual({
      schema: "prose-studio/project-v1",
      title: "Frost",
      format: "Chapter",
      artwork: "book:1:1",
      pieces: [
        {
          title: "Quarry",
          format: "Chapter",
          text: unicodeText,
          brief: "Keep the description.",
          source: "Notebook",
        },
        {
          title: "Tunnel",
          format: "Chapter",
          text: "One crossing.",
        },
      ],
    });
    expect(raw).not.toMatch(/Private|secret|voice|headId|generation|notes/);
    expect(
      requests
        .filter((r) => r.url.pathname.includes("/pieces/"))
        .map((r) => r.url.pathname.split("/").pop()),
    ).toEqual(["first", "second"]);
  });

  it("refuses to export when the fresh project ordering or generations changed", async () => {
    const c = copy();
    const { click } = captureDownload();
    let projectReads = 0;
    open("/projects/volume", (path) => {
      if (!path.endsWith("/volume")) return undefined;
      projectReads += 1;
      if (projectReads === 1) return Response.json(savedProject);
      return Response.json({
        ...savedProject,
        pieces: [
          { ...savedProject.pieces[0], generation: 9 },
          savedProject.pieces[1],
          savedProject.pieces[2],
        ],
      });
    });
    fireEvent.click(
      await screen.findByText(c.download, { selector: "summary" }),
    );
    fireEvent.click(screen.getByRole("button", { name: c.download }));
    expect(await screen.findByRole("alert")).toHaveTextContent(c.error);
    expect(click).not.toHaveBeenCalled();
    expect(requests.some((r) => r.url.pathname.includes("/pieces/"))).toBe(
      false,
    );
  });

  it("stops without a partial export when a saved piece changed or failed", async () => {
    const c = copy();
    const { click } = captureDownload();
    open("/projects/volume", (path) => {
      if (path.endsWith("/volume")) return Response.json(savedProject);
      if (path.endsWith("/pieces/first"))
        return Response.json({
          ...savedProject.pieces[0],
          generation: 99,
          text: "Changed.",
        });
      return undefined;
    });
    fireEvent.click(
      await screen.findByText(c.download, { selector: "summary" }),
    );
    fireEvent.click(screen.getByRole("button", { name: c.download }));
    expect(await screen.findByRole("alert")).toHaveTextContent(c.error);
    expect(click).not.toHaveBeenCalled();
  });

  it("refuses a mixed export when a piece belongs to another project", async () => {
    const c = copy();
    const { click } = captureDownload();
    open("/projects/volume", (path) => {
      if (path.endsWith("/volume")) return Response.json(savedProject);
      if (path.endsWith("/pieces/first"))
        return Response.json({
          ...savedProject.pieces[0],
          projectId: "other",
          text: "Wrong volume.",
        });
      return undefined;
    });
    fireEvent.click(
      await screen.findByText(c.download, { selector: "summary" }),
    );
    fireEvent.click(screen.getByRole("button", { name: c.download }));
    expect(await screen.findByRole("alert")).toHaveTextContent(c.error);
    expect(click).not.toHaveBeenCalled();
  });

  it("stops when the project changes while pieces are being read", async () => {
    const c = copy();
    const { click } = captureDownload();
    let projectReads = 0;
    open("/projects/volume", (path) => {
      if (path.endsWith("/volume")) {
        projectReads += 1;
        if (projectReads <= 2) return Response.json(savedProject);
        return Response.json({
          ...savedProject,
          title: "Edited",
          generation: 4,
          artwork: "book:2:1",
          pieces: [
            savedProject.pieces[1],
            savedProject.pieces[0],
          ],
        });
      }
      if (path.endsWith("/pieces/first"))
        return Response.json({ ...savedProject.pieces[0], text: unicodeText });
      if (path.endsWith("/pieces/second"))
        return Response.json({
          ...savedProject.pieces[1],
          text: "One crossing.",
        });
      return undefined;
    });
    fireEvent.click(
      await screen.findByText(c.download, { selector: "summary" }),
    );
    fireEvent.click(screen.getByRole("button", { name: c.download }));
    expect(await screen.findByRole("alert")).toHaveTextContent(c.error);
    expect(click).not.toHaveBeenCalled();
    expect(
      requests
        .filter((r) => r.url.pathname.includes("/pieces/"))
        .map((r) => r.url.pathname.split("/").pop()),
    ).toEqual(["first", "second"]);
    expect(projectReads).toBeGreaterThanOrEqual(3);
  });

  it("keeps the project format even when the first piece has another format", async () => {
    const c = copy();
    const { click, blob } = captureDownload();
    const project = {
      ...savedProject,
      format: "Marketing",
      pieces: [
        {
          ...savedProject.pieces[0],
          format: "Social post",
        },
        {
          ...savedProject.pieces[1],
          format: "Social post",
        },
        savedProject.pieces[2],
      ],
    };
    open("/projects/volume", (path) => {
      if (path.endsWith("/volume")) return Response.json(project);
      if (path.endsWith("/pieces/first"))
        return Response.json({
          ...project.pieces[0],
          text: unicodeText,
        });
      if (path.endsWith("/pieces/second"))
        return Response.json({
          ...project.pieces[1],
          text: "One crossing.",
        });
      return undefined;
    });
    fireEvent.click(
      await screen.findByText(c.download, { selector: "summary" }),
    );
    fireEvent.click(screen.getByRole("button", { name: c.download }));
    await waitFor(() => expect(click).toHaveBeenCalledTimes(1));
    const parsed = parseProjectFile(await readBlob(blob()!));
    expect(parsed.format).toBe("Marketing");
    expect(parsed.pieces.map((piece) => piece.format)).toEqual([
      "Social post",
      "Social post",
    ]);
  });
});
