import { uploadFile } from "../../api/client";

export type Draft = {
  title: string;
  format: string;
  project: string;
  name: string;
  text: string;
  brief: string;
  source: string;
  voice: string;
  situation: string;
  receipt: string;
  split: boolean;
  excluded: number[];
  key: string;
};
export type Intake = { generation: number; draft: Draft | null };

export function sections(text: string, title: string) {
  const parts: { title: string; text: string }[] = [];
  let start = 0,
    name = title;
  for (const match of text.matchAll(/^# [^\r\n]+(?:\r?\n|$)/gm)) {
    const i = match.index;
    if (i || start) parts.push({ title: name, text: text.slice(start, i) });
    name = match[0].slice(2).trim() || title;
    start = i + match[0].length;
  }
  if (start) parts.push({ title: name, text: text.slice(start) });
  return parts;
}

export function deskFile(raw: string) {
  const entry: unknown = JSON.parse(raw);
  if (
    !entry ||
    typeof entry !== "object" ||
    !("body" in entry) ||
    typeof entry.body !== "string" ||
    !entry.body.trim()
  )
    throw new Error("Choose a Content Desk draft with a text body.");
  return {
    title:
      "title" in entry && typeof entry.title === "string" ? entry.title : "",
    name:
      "project" in entry && typeof entry.project === "string"
        ? entry.project
        : "",
    text: entry.body,
    format:
      "channel" in entry && typeof entry.channel === "string" && entry.channel
        ? entry.channel
        : "Essay",
    receipt:
      "Independent Content Desk copy. Only the project name, title, channel and body were read. No return link was created.",
  };
}

export async function readDraft(file: File) {
  if (file.size >= 20 * 1024 * 1024)
    throw new Error("Choose a file under 20 MB.");
  const title = file.name.replace(/\.[^.]+$/, "");
  if (/\.json$/i.test(file.name)) return deskFile(await file.text());
  if (/\.(txt|md|markdown)$/i.test(file.name)) {
    const text = new TextDecoder("utf-8", { fatal: true }).decode(
      await file.arrayBuffer(),
    );
    if (!text.trim() || text.includes("\0"))
      throw new Error("Choose a nonempty UTF-8 text file.");
    return { title, text, receipt: file.name + " · UTF-8 text" };
  }
  if (!/\.(pdf|docx|doc)$/i.test(file.name))
    throw new Error("Choose Word, PDF, Markdown, text or Content Desk JSON.");
  const form = new FormData();
  form.append("file", file);
  const response = await uploadFile("/formats/import", form);
  if (!response.ok)
    throw new Error(
      (await response.text()).slice(0, 300) || "Could not read this document.",
    );
  const result: unknown = await response.json();
  if (
    !result ||
    typeof result !== "object" ||
    !("text" in result) ||
    typeof result.text !== "string"
  )
    throw new Error("The document service did not return text.");
  const header =
    "header" in result && typeof result.header === "string"
      ? result.header
      : "";
  const footer =
    "footer" in result && typeof result.footer === "string"
      ? result.footer
      : "";
  if (!result.text.trim())
    throw new Error(
      "No editable text found. Extract the text from the scan first.",
    );
  return {
    title,
    text: result.text,
    format: /\.docx?$/i.test(file.name) ? "Chapter" : "Essay",
    receipt: [
      file.name,
      "Editable text only. Check tables, links, footnotes and tracked changes. Layout, images and comments are not preserved.",
      header && "Header omitted — " + header,
      footer && "Footer omitted — " + footer,
    ]
      .filter(Boolean)
      .join("\n"),
  };
}

// The intake endpoint also accepts drafts from the CLI. A previous client may
// have saved only a title and text. Preserve compatible fields, reject malformed
// shapes before they reach controlled inputs, and never import command metadata.
export function hydrateDraft(input: unknown, defaults: Draft): Draft {
  if (!input || typeof input !== "object" || Array.isArray(input))
    return defaults;
  const draft = { ...defaults };
  for (const field of [
    "name",
    "project",
    "title",
    "brief",
    "source",
    "voice",
    "situation",
    "format",
    "text",
    "receipt",
    "key",
  ] as const) {
    const value: unknown = Object.getOwnPropertyDescriptor(input, field)?.value;
    if (
      typeof value === "string" &&
      (field !== "key" || /^[a-z0-9-]{1,100}$/i.test(value))
    )
      draft[field] = value;
  }
  if ("split" in input && input.split === true) draft.split = true;
  if ("excluded" in input && Array.isArray(input.excluded))
    draft.excluded = input.excluded.filter(
      (n: unknown): n is number =>
        typeof n === "number" && Number.isSafeInteger(n) && n >= 0,
    );
  return draft;
}
