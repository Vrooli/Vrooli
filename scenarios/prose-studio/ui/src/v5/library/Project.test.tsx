import { i18n } from "../../i18n";
import { strings } from "../../consts/strings";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { expect, it } from "vitest";
import { open, requests } from "../../test-utils/library";

function containing(control: HTMLElement, selector: string) {
  const group = control.closest(selector);
  if (!(group instanceof HTMLElement))
    throw new Error("Missing container for " + selector);
  return within(group);
}

it("sends the complete ordered identifiers against the current generation", async () => {
  open("/projects/volume");
  fireEvent.click(
    await screen.findByRole("button", { name: "Move Tunnel up" }),
  );
  await waitFor(() =>
    expect(requests.some((r) => r.init?.method === "PATCH")).toBeTruthy(),
  );
  const init = requests.find((r) => r.init?.method === "PATCH")?.init;
  expect(new Headers(init?.headers).get("if-match")).toEqual('"3"');
  expect(init?.body).toBe(JSON.stringify({ order: ["second", "first"] }));
});

it("recovers a missing link with one deliberate retry", async () => {
  let attempts = 0;
  open("/projects/volume", (path) =>
    path.endsWith("/volume") && ++attempts === 1
      ? Response.json({ message: "No longer available" }, { status: 404 })
      : undefined,
  );
  fireEvent.click(await screen.findByRole("button", { name: /Retry/ }));
  expect(await screen.findByRole("heading", { name: "Frost" })).toBeVisible();
  expect(attempts).toBe(2);
});

it("stores a custom jacket on the project without writing the manuscript", async () => {
  const router = open("/projects/volume?cover=1");
  fireEvent.change(await screen.findByRole("combobox", { name: /Object/ }), {
    target: { value: "mag" },
  });
  fireEvent.change(screen.getByRole("combobox", { name: /Illustration/ }), {
    target: { value: "3" },
  });
  fireEvent.change(screen.getByRole("combobox", { name: /Palette/ }), {
    target: { value: "4" },
  });
  fireEvent.click(
    screen.getByRole("button", {
      name: i18n.t(strings.studioShelf.useThisCover),
    }),
  );
  await waitFor(() => expect(router()).toBe("/projects/volume"));
  expect(
    requests.filter((x) => x.init?.method !== "GET").map((x) => x.init?.body),
  ).toEqual(['{"artwork":"mag:3:4"}']);
});

it("archives a project with the displayed generation and returns to the shelf", async () => {
  const router = open("/projects/volume");
  fireEvent.click(
    await screen.findByRole("button", {
      name: i18n.t(strings.studioShelf.archiveproject),
    }),
  );
  await waitFor(() => expect(router()).toBe("/"));
  const patch = requests.find((r) => r.init?.method === "PATCH")?.init;
  expect(patch?.body).toBe('{"archived":true}');
  expect(new Headers(patch?.headers).get("If-Match")).toBe('"3"');
});

it("sets aside only the selected chapter against its own generation", async () => {
  open("/projects/volume");
  const chapter = containing(
    await screen.findByRole("link", { name: /Tunnel/ }),
    ".outline-piece",
  );
  fireEvent.click(chapter.getByText(i18n.t(strings.studioShelf.pieceOptions)));
  fireEvent.click(chapter.getByText(i18n.t(strings.studioShelf.setAside)));
  await waitFor(() =>
    expect(requests.some((r) => r.init?.method === "PUT")).toBe(true),
  );
  const change = requests.find((r) => r.init?.method === "PUT");
  expect(change?.url.pathname).toMatch(/pieces\/second\/working$/);
  expect(change?.init?.body).toBe('{"cut":true}');
  expect(new Headers(change?.init?.headers).get("If-Match")).toBe('"11"');
});

it("duplicates the active text and brief without leaking private notes or head IDs", async () => {
  open("/projects/volume");
  fireEvent.click(
    containing(
      await screen.findByLabelText(i18n.t(strings.studioShelf.projectName)),
      "fieldset",
    ).getByText(i18n.t(strings.studioShelf.duplicate)),
  );
  await waitFor(() =>
    expect(requests.some((r) => r.init?.method === "POST")).toBe(true),
  );
  const copy = requests.find((r) => r.init?.method === "POST")?.init?.body;
  expect(copy).toContain("Frost (copy)");
  expect(copy).toContain("Keep the description.");
  expect(copy).toContain("Tunnel");
  expect(copy).not.toMatch(/notes|headId|private/i);
});

it("stops a copy when a chapter changed since the list opened", async () => {
  open("/projects/volume", (path) =>
    path.endsWith("/pieces/first")
      ? Response.json({ generation: 9 })
      : undefined,
  );
  fireEvent.click(
    containing(
      await screen.findByLabelText(i18n.t(strings.studioShelf.projectName)),
      "fieldset",
    ).getByText(i18n.t(strings.studioShelf.duplicate)),
  );
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "Refresh before copying",
  );
  expect(requests.some((r) => r.init?.method === "POST")).toBe(false);
});

it("renames the project and keeps its library pin independent", async () => {
  open("/projects/volume");
  fireEvent.change(
    await screen.findByLabelText(i18n.t(strings.studioShelf.projectName)),
    {
      target: { value: "  Passage  " },
    },
  );
  fireEvent.click(
    containing(
      screen.getByLabelText(i18n.t(strings.studioShelf.projectName)),
      "fieldset",
    ).getByText(i18n.t(strings.studioShelf.rename)),
  );
  const pin = screen.getByRole("button", {
    name: i18n.t(strings.studioShelf.pin),
  });
  await waitFor(() => expect(pin).toBeEnabled());
  fireEvent.click(pin);
  await waitFor(() =>
    expect(
      requests
        .filter((r) => r.init?.method === "PATCH")
        .map((r) => r.init?.body),
    ).toEqual(['{"title":"Passage"}', '{"pinned":true}']),
  );
});
