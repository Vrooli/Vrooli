import { i18n } from "../../i18n";
import { strings } from "../../consts/strings";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { open, project, requests } from "../../test-utils/library";

it("uses the same matched chapter in list and cover views and preserves the search", async () => {
  const router = open("/?q=old&status=changed");
  const card = await screen.findByRole("link", { name: /Tunnel/ });
  expect(card).toHaveAttribute("href", "/pieces/second/write");
  fireEvent.click(
    screen.getByRole("button", { name: i18n.t(strings.studioShelf.list) }),
  );
  await waitFor(() => expect(router()).toContain("view=list"));
  expect(router()).toContain("q=old");
  expect(screen.getByRole("link", { name: /Tunnel/ })).toHaveAttribute(
    "href",
    "/pieces/second/write",
  );
  expect(requests.filter((r) => r.url.searchParams.has("q"))).toHaveLength(1);
});

it("resumes the open note on the matching chapter", async () => {
  const target = {
    ...project,
    matchedPieceId: "first",
    pieces: [project.pieces[0], { ...project.pieces[1], openNotes: 1 }],
  };
  open("/?scope=pinned");
  vi.stubGlobal("fetch", (input: string) =>
    Response.json(
      input.includes("pieces/second")
        ? { notes: [{ id: "note", text: "Which crossing?" }] }
        : { projects: [target], formats: [], total: 1 },
    ),
  );
  fireEvent.click(await screen.findByRole("button", { name: /Active/ }));
  const thread = await screen.findByRole("link", { name: /Which crossing/ });
  expect(thread).toHaveAttribute(
    "href",
    "/pieces/second/write?tab=Notes&note=note",
  );
  expect(screen.getByRole("link", { name: /Tunnel/ })).toHaveAttribute(
    "href",
    "/pieces/second/write",
  );
});

it("keeps version-only passages out of current text and deep links to the exact revision", async () => {
  const router = open("/?search=1", (path) =>
    path.endsWith("/search")
      ? Response.json({
          matches: [
            {
              kind: "note",
              pieceId: "first",
              title: "Quarry",
              text: "Where was the exit?",
            },
            {
              kind: "version",
              pieceId: "second",
              revisionId: "v/4",
              title: "Tunnel",
              text: "The exit was here.",
            },
          ],
        })
      : undefined,
  );
  const field = await screen.findByRole("searchbox");
  expect(field).toHaveFocus();
  fireEvent.change(field, { target: { value: "exit" } });
  expect(await screen.findByRole("link", { name: /Quarry/ })).toHaveAttribute(
    "href",
    "/pieces/first/write?tab=Notes",
  );
  expect(screen.queryByRole("link", { name: /Tunnel/ })).toBeNull();
  fireEvent.click(
    screen.getByRole("link", {
      name: i18n.t(strings.studioShelf.searchversions),
    }),
  );
  expect(await screen.findByRole("link", { name: /Tunnel/ })).toHaveAttribute(
    "href",
    "/pieces/second/versions?revision=v%2F4",
  );
  expect(router()).toContain("q=exit");
});

it("resets pagination on a changed filter but retains the writing format and view", async () => {
  const router = open("/?cursor=token&format=Chapter&view=list");
  await screen.findByRole("link", { name: /Tunnel/ });
  fireEvent.change(screen.getByRole("combobox", { name: /Review status/ }), {
    target: { value: "review" },
  });
  await waitFor(() => expect(router()).toContain("status=review"));
  expect(router()).not.toContain("cursor");
  expect(router()).toContain("format=Chapter");
  expect(router()).toContain("view=list");
  fireEvent.click(
    screen.getByRole("button", { name: i18n.t(strings.studioShelf.covers) }),
  );
  await waitFor(() => expect(router()).toContain("view=grid"));
  fireEvent.click(
    screen.getByRole("button", { name: i18n.t(strings.studioShelf.unfiled) }),
  );
  await waitFor(() => expect(router()).toContain("scope=unfiled"));
});

it("keeps the empty workspace useful and allows a direct import", async () => {
  open("/", (path) =>
    path.endsWith("/projects")
      ? Response.json({ total: 0, projects: [] })
      : undefined,
  );
  expect(
    await screen.findByRole("heading", {
      name: i18n.t(strings.studioShelf.acleanpage),
    }),
  ).toBeVisible();
  expect(
    screen.getByRole("link", { name: /Bring in a draft/ }),
  ).toHaveAttribute("href", "/new?mode=import");
  expect(screen.getByRole("link", { name: /Start writing/ })).toHaveAttribute(
    "href",
    "/new",
  );
});

it("combines shelf filters and resets a cursor when typing", async () => {
  const router = open("/", (path) =>
    path.endsWith("/projects")
      ? Response.json({
          projects: [project],
          formats: ["Chapter"],
          total: 25,
          nextCursor: "more",
        })
      : undefined,
  );
  fireEvent.click(await screen.findByRole("button", { name: /Next page/ }));
  await waitFor(() => expect(router()).toContain("cursor=more"));
  fireEvent.click(await screen.findByRole("button", { name: /First page/ }));
  await waitFor(() => expect(router()).not.toContain("cursor="));
  fireEvent.change(
    screen.getByRole("combobox", { name: i18n.t(strings.studioShelf.sortBy) }),
    {
      target: { value: "words" },
    },
  );
  await screen.findByRole("option", { name: "Chapter" });
  fireEvent.change(
    screen.getByRole("combobox", { name: i18n.t(strings.studioShelf.format) }),
    {
      target: { value: "Chapter" },
    },
  );
  await waitFor(() => expect(router()).toContain("format=Chapter"));
  fireEvent.change(screen.getByRole("searchbox"), {
    target: { value: "stone" },
  });
  await waitFor(() => expect(router()).toContain("q=stone"));
  expect(router()).toContain("format=Chapter");
  expect(router()).toContain("order=words");
});
