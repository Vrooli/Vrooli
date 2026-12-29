import { transferableAbortController } from "node:util";
import type { ReactElement } from "react";
import { afterEach, vi } from "vitest";
import { cleanup, fireEvent, screen } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { strings } from "../../consts/strings";
import type { Piece, Project } from "../desk";
import { Editor } from "./index";

export const copy = strings.studioEditor;
export const chapter: Piece = {
  id: "port",
  projectId: "guide",
  format: "Chapter",
  title: "Arrival",
  text: "Take route 7. Take the ferry. Take exit 3.",
  source: "Timetable, route 7",
  notes: [],
  generation: 4,
  headId: "v4",
  runId: "",
  version: 4,
  updatedAt: "2026-06-09",
  words: 9,
  openNotes: 0,
  status: "changed",
  position: 1,
  cut: false,
};
export const nextChapter = {
  ...chapter,
  id: "hill",
  title: "The climb",
  position: 2,
  text: "Follow the switchbacks.",
};
export const guide: Project = {
  ...chapter,
  id: "guide",
  title: "Island walks",
  artwork: "0",
  archived: false,
  unfiled: false,
  pinned: false,
  pieces: [chapter, nextChapter, { ...chapter, id: "deleted", cut: true }],
};

export const change = (field: HTMLElement, value: string) =>
  fireEvent.change(field, { target: { value } });
export const button = (name: string) => screen.getByRole("button", { name });
export const press = async (name: string) =>
  fireEvent.click(await screen.findByRole("button", { name }));
export const enter = (name: string, value: string) =>
  change(screen.getByRole("textbox", { name }), value);
export const unavailable = () =>
  Response.json(
    { message: "Connection lost", code: "unavailable" },
    { status: 503 },
  );
type Call = {
  path: string;
  method: string;
  body: Record<string, unknown>;
  tag: string | null;
  key: string | null;
};
type Handler = (call: Call) => unknown;

function requestBody(value: RequestInit["body"]): Record<string, unknown> {
  if (typeof value !== "string") return {};
  const parsed: unknown = JSON.parse(value);
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed))
    throw Error("Expected JSON object");
  return Object.fromEntries(Object.entries(parsed));
}

const originalScroll = Object.getOwnPropertyDescriptor(
  HTMLElement.prototype,
  "scrollIntoView",
);
afterEach(() => {
  if (originalScroll)
    Object.defineProperty(
      HTMLElement.prototype,
      "scrollIntoView",
      originalScroll,
    );
  else Reflect.deleteProperty(HTMLElement.prototype, "scrollIntoView");
  cleanup();
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
});

export function launchEditor(
  render: (ui: ReactElement, options: { withoutRouter: boolean }) => unknown,
) {
  return (
    view: string,
    handler: Handler = () => undefined,
    initial: Piece = chapter,
  ) => {
    const calls: Call[] = [];
    vi.stubGlobal("AbortController", transferableAbortController().constructor);
    vi.stubGlobal("scrollTo", vi.fn());

    HTMLElement.prototype.scrollIntoView = vi.fn();
    const router = createMemoryRouter(
      [
        { path: "/pieces/:id/:view", element: <Editor /> },
        { path: "/", element: <main /> },
      ],
      {
        initialEntries: ["/pieces/port/" + view],
        future: { v7_relativeSplatPath: true },
      },
    );
    vi.stubGlobal("fetch", async (url: string, opts?: RequestInit) => {
      const path = new URL(url, location.href).pathname.replace(
        /^.*\/api\/v1\/(studio\/)?/,
        "/",
      );
      const headers = new Headers(opts?.headers);
      const call: Call = {
        path,
        body: requestBody(opts?.body),
        method: opts?.method ?? "GET",
        tag: headers.get("If-Match"),
        key: headers.get("Idempotency-Key"),
      };
      calls.push(call);
      const custom = await handler(call);
      if (custom !== undefined)
        return custom instanceof Response ? custom : Response.json(custom);
      const get: Record<string, unknown> = {
        "/pieces/port": initial,
        "/pieces/hill": nextChapter,
        "/projects/guide": guide,
        "/pieces/port/requests": [],
        "/pieces/port/versions": { versions: [] },
        "/pieces/port/destination": { kind: "" },
        "/voices": [{ key: "Field notes" }],
        "/situations": [{ title: "Walking guide" }],
      };
      if (call.method === "POST" && path === "/inspection/analyze")
        return Response.json({ findings: [], limitations: [], detectors: [] });
      if (call.method === "GET" && path in get) return Response.json(get[path]);
      throw Error("Unexpected editor request " + call.method + " " + path);
    });
    render(
      <RouterProvider router={router} future={{ v7_startTransition: true }} />,
      { withoutRouter: true },
    );
    return {
      calls,
      router,
      requests: (path: string) =>
        calls.filter((c) => c.path === path && c.method !== "GET"),
    };
  };
}
