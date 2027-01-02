import { expect, it, vi } from "vitest";
import { act, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "../../test-utils";
import {
  launchEditor,
  chapter,
  nextChapter,
  change,
  press,
  button,
  copy as c,
  unavailable,
} from "./editorFixture";

const open = launchEditor(renderWithProviders);

const readBlob = (blob: Blob) =>
  new Promise<string>((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const result = reader.result;
      resolve(typeof result === "string" ? result : "");
    };
    reader.onerror = () =>
      reject(reader.error instanceof Error ? reader.error : new Error("Read failed"));
    reader.readAsText(blob);
  });

it("keeps source text as the default without fetching a clean preview", async () => {
  const { requests } = open("export");
  const format = await screen.findByRole("combobox", { name: c.fileFormat });
  expect(format).toHaveValue("txt");
  expect(
    screen.getByRole("textbox", { name: c.cleanCopy }),
  ).toHaveValue(chapter.text);
  expect(
    screen.getByRole("option", { name: c.cleanTextFile }),
  ).toBeInTheDocument();
  expect(requests("/formats/export")).toHaveLength(0);
});

it("previews, copies and downloads the exact clean response after receipt checks", async () => {
  const source = {
    ...chapter,
    text: "**Take** route 7. [Map](https://example.org)",
    source: "Private timetable notes",
    brief: "Private brief instructions",
  };
  const clean = "Take route 7. Map: https://example.org";
  const writeText = vi.fn().mockResolvedValue(undefined);
  vi.stubGlobal("navigator", { clipboard: { writeText } });
  const created: Blob[] = [];
  vi.stubGlobal(
    "URL",
    class extends URL {
      static createObjectURL = (blob: Blob) => {
        created.push(blob);
        return "blob:clean-copy";
      };
      static revokeObjectURL = vi.fn();
    },
  );
  const click = vi
    .spyOn(HTMLAnchorElement.prototype, "click")
    .mockImplementation(() => {});
  const { requests } = open(
    "export",
    ({ path }) => {
      if (path.endsWith("/handback"))
        return {
          ...source,
          pieceId: source.id,
          title: source.title,
          text: source.text,
        };
      if (path === "/formats/export")
        return new Response(clean, {
          headers: { "Content-Type": "text/plain; charset=utf-8" },
        });
    },
    source,
  );
  change(
    await screen.findByRole("combobox", { name: c.fileFormat }),
    "plain",
  );
  const preview = screen.getByRole("textbox", { name: c.cleanCopy });
  await waitFor(() => expect(preview).toHaveValue(clean));
  expect(button(c.downloadText)).toBeEnabled();
  expect(requests("/formats/export")).toHaveLength(1);
  expect(requests("/formats/export")[0]?.body).toEqual({
    format: "plain",
    language: "und",
    title: source.title,
    chapters: [{ title: "", text: source.text }],
  });
  expect(requests("/formats/export")[0]?.body).not.toHaveProperty("source");
  expect(requests("/formats/export")[0]?.body).not.toHaveProperty("brief");
  expect(requests("/pieces/port/handback")).toHaveLength(0);

  await press(c.copy);
  await screen.findByText(c.copied);
  expect(writeText).toHaveBeenCalledWith(clean);
  expect(requests("/pieces/port/handback")).toHaveLength(1);

  await press(c.downloadText);
  await screen.findByText(c.downloadStarted);
  expect(click.mock.instances.at(-1)).toHaveProperty(
    "download",
    source.title + ".txt",
  );
  expect(await readBlob(created.at(-1)!)).toBe(clean);
  expect(requests("/formats/export")).toHaveLength(1);
  expect(requests("/pieces/port/handback")).toHaveLength(2);
});

it("ignores a stale clean preview after the scope changes", async () => {
  let resolvePiece!: (response: Response) => void;
  let resolveProject!: (response: Response) => void;
  const { requests } = open("export", ({ path, body }) => {
    if (path !== "/formats/export") return;
    return new Promise<Response>((resolve) => {
      if (body.title === chapter.title) resolvePiece = resolve;
      else resolveProject = resolve;
    });
  });
  change(
    await screen.findByRole("combobox", { name: c.fileFormat }),
    "plain",
  );
  await waitFor(() => expect(requests("/formats/export")).toHaveLength(1));
  expect(button(c.copy)).toBeDisabled();
  expect(button(c.downloadText)).toBeDisabled();
  change(screen.getByRole("combobox", { name: c.scope }), "project");
  await waitFor(() => expect(requests("/formats/export")).toHaveLength(2));
  expect(requests("/formats/export")[1]?.body).toEqual({
    format: "plain",
    language: "und",
    title: "Island walks",
    chapters: [
      { title: chapter.title, text: chapter.text },
      { title: nextChapter.title, text: nextChapter.text },
    ],
  });
  await act(async () => {
    resolveProject(
      new Response("Island walks clean", {
        headers: { "Content-Type": "text/plain" },
      }),
    );
    await Promise.resolve();
  });
  const preview = screen.getByRole("textbox", { name: c.cleanCopy });
  await waitFor(() => expect(preview).toHaveValue("Island walks clean"));
  await act(async () => {
    resolvePiece(
      new Response("Stale piece clean", {
        headers: { "Content-Type": "text/plain" },
      }),
    );
    await Promise.resolve();
  });
  await waitFor(() => expect(preview).toHaveValue("Island walks clean"));
  expect(button(c.downloadText)).toBeEnabled();
});

it("disables clean copy and download on preview failure and recovers", async () => {
  const { requests } = open("export", ({ path }) =>
    path === "/formats/export" ? unavailable() : undefined,
  );
  const format = await screen.findByRole("combobox", { name: c.fileFormat });
  change(format, "plain");
  expect(await screen.findByRole("alert")).toHaveTextContent(c.exportFailed);
  expect(button(c.copy)).toBeDisabled();
  expect(button(c.downloadText)).toBeDisabled();
  expect(screen.getByRole("textbox", { name: c.cleanCopy })).toHaveValue("");

  change(format, "txt");
  await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
  expect(button(c.copy)).toBeEnabled();
  expect(button(c.downloadText)).toBeEnabled();
  expect(
    screen.getByRole("textbox", { name: c.cleanCopy }),
  ).toHaveValue(chapter.text);
  expect(requests("/formats/export")).toHaveLength(1);
});
