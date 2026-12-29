import { renderWithProviders } from "./index";
import { cleanup } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router-dom";
import { transferableAbortController } from "node:util";
import { afterEach, beforeEach, vi } from "vitest";
import { setLocale } from "../i18n";
import { Library, Project, NewPiece } from "../v5/library";

export const project = {
  id: "volume",
  title: "Frost",
  generation: 3,
  format: "Chapter",
  status: "changed",
  artwork: "book:1:1",
  matchedPieceId: "second",
  pieces: [
    {
      id: "first",
      projectId: "volume",
      generation: 8,
      title: "Quarry",
      format: "Chapter",
      status: "reviewed",
    },
    {
      id: "second",
      projectId: "volume",
      generation: 11,
      title: "Tunnel",
      format: "Chapter",
      status: "changed",
    },
  ],
};
export const requests: { url: URL; init?: RequestInit }[] = [];
export function open(
  initial: string,
  respond?: (path: string, init?: RequestInit) => Response | undefined,
) {
  vi.stubGlobal("fetch", (input: string, init?: RequestInit) => {
    const url = new URL(input, window.location.href);
    requests.push({ url, init });
    const path = url.pathname;
    const override = respond?.(path, init);
    if (override) return override;
    if (path.endsWith("/volume") || init?.method === "POST")
      return Response.json(project);
    if (path.endsWith("/projects"))
      return Response.json({
        projects: [project],
        total: 1,
        formats: ["Chapter"],
      });
    if (path.endsWith("/working")) return Response.json({});
    if (path.includes("/pieces/")) {
      const piece = project.pieces.find((p) => path.endsWith("/" + p.id));
      return Response.json({
        ...piece,
        text: "One crossing.",
        brief: "Keep the description.",
        notes: [{ text: "Private" }],
        headId: "private",
      });
    }
    if (path.endsWith("/intake"))
      return Response.json({ generation: 4, draft: null });
    if (path.endsWith("/defaults"))
      return Response.json({ situation: "", voice: "" });
    return Response.json([]);
  });
  vi.stubGlobal("AbortController", transferableAbortController().constructor);
  const router = createMemoryRouter(
    [
      { path: "/", element: <Library /> },
      { path: "/projects/:id", element: <Project /> },
      { path: "/new", element: <NewPiece /> },
      { path: "/pieces/:id/write", element: <div /> },
      { path: "/pieces/:id/brief", element: <div /> },
    ],
    { initialEntries: [initial], future: { v7_relativeSplatPath: true } },
  );
  renderWithProviders(
    <RouterProvider router={router} future={{ v7_startTransition: true }} />,
    { withoutRouter: true },
  );
  return () => router.state.location.pathname + router.state.location.search;
}
beforeEach(async () => {
  await setLocale("en");
  requests.length = 0;
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});
