import { titleOf } from "./photos/data";
import en from "./i18n/locales/en.json";
import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { renderWithProviders } from "./test-utils";
import { i18n } from "./i18n";
import App from "./App";

const lib = {
  id: "home",
  name: "My photos",
  timezone: "UTC",
  default_metadata_policy: "basic",
  created_at: "",
  updated_at: "",
};
const base = "/library/libraries/home";
const album = {
  id: "trips",
  library_id: lib.id,
  label: "Family trips",
  created_at: "",
  updated_at: "",
  asset_count: 1,
};
const person = { id: "p", library_id: lib.id, label: "Mei", kind: "person", cover_asset_id: "one", created_at: "" };
const photo = {
  library_id: lib.id,
  id: "one",
  relative_path: "trip/Harbour.png",
  sha256: "hash",
  blob_ref: "a.png",
  media_type: "image/png",
  format: "png",
  width: 3072,
  height: 2048,
  orientation: 1,
  size_bytes: 2000,
  location_count: 1,
  imported_at: "2026-03-27T13:00:00Z",
  words: "Pier 24",
  things: ["water"],
};
const other = { ...photo, id: "two", relative_path: "trip/Coast.png", favorite: true };
const decision = { verdict: "allow", id: "d-15", origin: { made: "camera", sell: "unknown" } };
const button = (name: string | RegExp) => screen.getByRole("button", { name });
const press = (name: string | RegExp) => fireEvent.click(button(name));
const field = (name: string, value: string) => fireEvent.change(screen.getByLabelText(name), { target: { value } });
const clickPhoto = async () => fireEvent.click(await screen.findByRole("button", { name: "Harbour" }));

type Reply = (method: string, body: unknown, url: URL) => unknown;
const replies = new Map<string, Reply>();
const calls: { method: string; path: string; body: unknown }[] = [];
const unknown: string[] = [];
function reply(path: string, value: unknown) {
  replies.set(path, () => value);
}
function start(path = "/") {
  history.replaceState(null, "", path);
  return renderWithProviders(<App />, { withRouter: false });
}

// Keep real routing, query lifecycle and JSON decoders. An unhandled request
// fails the test even when the component catches the resulting HTTP error.
beforeEach(async () => {
  await i18n.changeLanguage("en");
  sessionStorage.clear();
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(1080);
  HTMLDialogElement.prototype.showModal = function () {
    this.open = true;
  };
  HTMLDialogElement.prototype.close = function () {
    this.open = false;
  };
  HTMLElement.prototype.scrollIntoView = vi.fn();
  vi.stubGlobal(
    "fetch",
    vi.fn((input: RequestInfo | URL, init: RequestInit = {}) => {
      const url = new URL(input instanceof Request ? input.url : input, location.href);
      const path = url.pathname.replace(/^.*\/api\/v1/, "");
      if (path.endsWith("/vrooli.image_tools.v1.jobs.JobsService/ListJobs")) {
        return Promise.resolve(Response.json({ jobs: [] }));
      }
      const method = init.method || "GET";
      const body: unknown = typeof init.body === "string" ? JSON.parse(init.body) : init.body;
      calls.push({ method, path, body });
      const handle = replies.get(path);
      if (!handle) {
        unknown.push(method + " " + path);
        return Promise.resolve(new Response("Unknown path", { status: 404 }));
      }
      const result = handle(method, body, url);
      return Promise.resolve(result instanceof Response ? result : Response.json(result));
    }),
  );
  reply("/access", { mode: "personal_local", guest: false });
  reply("/library/libraries", { libraries: [lib] });
  reply(base + "/assets", { assets: [photo, other], next_cursor: "" });
  reply(base + "/assets/one/details", photo);
  reply(base + "/assets/two/details", other);
  reply(base + "/albums", { albums: [album] });
  reply(base + "/subjects", { subjects: [person, { ...person, label: "Lisa", id: "b" }] });
  reply(base + "/summary", { active: 2, private: 1, trash: 1, videos: 0 });
  reply(base + "/saved-searches", { saved_searches: [] });
  reply("/safety/send/check", decision);
});
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
  replies.clear();
  calls.length = 0;
  expect(unknown.splice(0)).toEqual([]);
});

it("waits for access and allows recovery before reading a library", async () => {
  reply("/access", Response.json({ message: "Locked" }, { status: 401 }));
  start();
  expect(await screen.findByRole("alert")).toHaveTextContent("Locked");
  expect(calls.map((c) => c.path)).toEqual(["/access"]);
  reply("/access", { guest: false });
  reply("/library/libraries", { libraries: [] });
  press("Try again");
  await screen.findByRole("heading", { name: "Your photos, at home" });
  for (const source of [/My phone/, /A folder/, /Google Photos/, /Immich library/]) {
    press(source);
    expect(screen.getByRole("heading")).toHaveTextContent("Look for people and pets?");
    press("Back");
  }
  expect(calls.every((c) => c.method === "GET")).toBe(true);
});

it("keeps a paired phone outside the library, clears its token and retries a failed upload", async () => {
  const path = base + "/pair/import";
  reply(path, new Response("Choose a smaller batch of files.", { status: 413 }));
  start("/#pair=home&token=short-lived");
  const file = new File(["stored bytes"], "test.jpg", { type: "image/jpeg" });
  const add = () => fireEvent.change(screen.getByLabelText(en.ui.chooseFiles), { target: { files: [file] } });
  expect(location.hash).toBe("");
  add();
  expect(await screen.findByRole("alert")).toHaveTextContent("Choose a smaller batch of files.");
  reply(path, { imported: 1 });
  add();
  expect(await screen.findByText("1 " + en.ui.added)).toBeVisible();
  expect(calls.map((c) => c.path)).toEqual([path, path]);
  expect((calls[1]?.body as FormData).get("token")).toBe("short-lived");
});

it("blocks guest deep links, hides names, and keeps an incorrect code in the unlock sheet", async () => {
  reply("/access", { guest: true });
  reply("/access/guest", new Response("Incorrect code", { status: 403 }));
  start("/private");
  await screen.findByRole("button", { name: "Leave guest view" });
  await waitFor(() => expect(screen.getAllByRole("button", { name: "Photo" })).toHaveLength(2));
  expect(screen.queryByText(titleOf(photo))).toBeNull();
  expect(screen.queryByRole("searchbox")).toBeNull();
  expect(screen.queryByText(en.ui.settings)).toBeNull();
  press("Leave guest view");
  field("6–12 digit code", "012345");
  fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Leave guest view" }));
  expect(await screen.findByRole("alert")).toHaveTextContent("Incorrect code");
  press("Close");
  expect(screen.queryByRole("dialog")).toBeNull();
});

it("keeps search in the URL and returns focus after browsing a series", async () => {
  start();
  await screen.findByRole("searchbox");
  fireEvent.keyDown(window, { key: "/" });
  expect(screen.getByRole("searchbox")).toHaveFocus();
  field("Search your photos", "pending");
  fireEvent.keyDown(window, { key: "Escape" });
  expect(screen.getByRole("searchbox")).toHaveValue("");
  field("Search your photos", "Mei");
  await screen.findByRole("button", { name: "Keep as an album" });
  press(/water/);
  await waitFor(() => expect(location.search).toContain("Mei+water"));
  fireEvent.keyDown(window, { key: "Escape" });
  await waitFor(() => expect(location.search).toBe(""));
  press("Months");
  expect(button("Months")).toHaveAttribute("aria-pressed", "true");
  press("Days");
  await clickPhoto();
  await screen.findByRole("button", { name: "Next photo" });
  press("Next photo");
  await waitFor(() => expect(location.pathname).toBe("/photo/two"));
  press("Previous photo");
  await waitFor(() => expect(location.pathname).toBe("/photo/one"));
  press("Back");
  expect(await screen.findByRole("button", { name: "Harbour" })).toHaveFocus();
});

it("expands a range, adds both photos to an album, and undoes a move to trash", async () => {
  reply(base + "/albums/trips/assets", { added_count: 2 });
  reply(base + "/assets/trash/batch", { updated_count: 1, lifecycle_state: "trashed" });
  reply(base + "/assets/restore/batch", { updated_count: 1, lifecycle_state: "active" });
  start();
  await screen.findByRole("button", { name: "Choose Harbour" });
  press("Choose Harbour");
  fireEvent.click(button("Coast"), { shiftKey: true });
  expect(screen.getByRole("heading", { level: 1 })).toHaveTextContent("2 chosen");
  expect(button("Edit together")).toBeEnabled();
  press("Add to");
  fireEvent.click(await screen.findByRole("button", { name: /Family trips/ }));
  await screen.findByText(en.ui.updated);
  expect(calls).toContainEqual({
    path: base + "/albums/trips/assets",
    method: "POST",
    body: { asset_ids: ["one", "two"] },
  });
  press("Dismiss");
  press("Choose photos");
  press("Harbour");
  press("Move to trash");
  fireEvent.click(await screen.findByRole("button", { name: "Undo" }));
  await waitFor(() =>
    expect(calls).toContainEqual({
      method: "POST",
      path: base + "/assets/restore/batch",
      body: { asset_ids: ["one"] },
    }),
  );
});

it("shows the actual trash date, puts one photo back and confirms irreversible emptying", async () => {
  reply(base + "/assets", { assets: [{ ...photo, trashed_at: "2026-06-23T12:30:00Z" }], next_cursor: "" });
  reply(base + "/assets/restore/batch", { updated_count: 1, lifecycle_state: "active" });
  reply(base + "/trash", new Response(null, { status: 204 }));
  start("/trash");
  await screen.findByText(/Photos stay here/);
  expect(screen.getByText(/Jun/)).toHaveAttribute("datetime", "2026-06-23T12:30:00Z");
  press("Put back");
  await screen.findByText(en.ui.backInPhotos);
  press("Empty");
  expect(calls.some((c) => c.method === "DELETE")).toBe(false);
  press("Delete permanently");
  await waitFor(() => expect(calls.some((c) => c.method === "DELETE" && c.path === base + "/trash")).toBe(true));
});

it("starts a person correction and lets the owner choose a new portrait", async () => {
  reply(base + "/subjects/p/cover", {});
  start("/collections");
  fireEvent.click(await screen.findByRole("link", { name: "Mei" }));
  fireEvent.click(await screen.findByRole("button", { name: "About Mei" }));
  field("Name", "Mei Ling");
  expect(button("Rename")).toBeEnabled();
  field("Join with", "b");
  expect(button("Join")).toBeEnabled();
  press("Correct a match");
  await clickPhoto();
  press("Add to");
  expect(button("Wrong person or pet")).toBeInTheDocument();
  press("Use as portrait");
  await screen.findByText(en.ui.updated);
  expect(calls).toContainEqual({ path: base + "/subjects/p/cover", method: "PUT", body: { asset_id: "one" } });
});

it("requires a fresh decision when the destination changes, even after a successful preview", async () => {
  start();
  await clickPhoto();
  press("Send out");
  await waitFor(() => expect(button("Save to Downloads")).toBeEnabled());
  press(/To print/);
  field("Print size", "6x4");
  await waitFor(() =>
    expect(calls.some((c) => c.path === "/safety/send/check" && (c.body as { width: number }).width === 1800)).toBe(
      true,
    ),
  );
  press(/Clear background/);
  expect(button("Cut out")).toBeVisible();
  press(/Square post/);
  reply("/safety/send/check", {
    ...decision,
    verdict: "refuse",
    because: [{ id: "license", level: 1, why: "Check this model’s license" }],
  });
  fireEvent.click(screen.getByText(en.ui.iPlanToSellIt));
  await screen.findByText(/^Check this model’s license$/);
  expect(button("Save to Downloads")).toBeDisabled();
  expect(calls.some((c) => c.path === "/safety/send")).toBe(false);
});

it("withholds covered images and remembers an explicit reveal for one photo only", async () => {
  reply(base + "/assets", {
    assets: [
      { ...photo, cover: true },
      { ...other, cover: true },
    ],
    next_cursor: "",
  });
  reply(base + "/assets/one/details", { ...photo, cover: true });
  reply(base + "/assets/two/details", { ...other, cover: true });
  start("/photo/one");
  await screen.findByRole("button", { name: "Show this photo" });
  expect(document.querySelector(".tz-zoom img")).toBeNull();
  press("Show this photo");
  expect(button("Send out")).toBeEnabled();
  press("Next photo");
  await screen.findByRole("button", { name: "Show this photo" });
  expect(screen.queryByRole("button", { name: "Send out" })).toBeNull();
});

it("keeps a note and star rating across a favourite and a category change", async () => {
  const item = base + "/assets/one";
  const tag = {
    id: "tag",
    library_id: "home",
    label: "Sea",
    created_at: "",
    assignment_source: "user",
    review_state: "accepted",
    confidence: 1,
  };
  reply(item + "/subjects", { subjects: [person] });
  reply(item + "/tags", { tags: [tag], imported_evidence: [], imported_evidence_truncated: false });
  reply(item + "/tags/tag", new Response(null, { status: 204 }));
  reply("/steps", { items: [] });
  const review = {
    library_id: lib.id,
    asset_id: "one",
    note: "High tide",
    rating: 3,
    favorite: false,
    review_state: "keep",
  };
  const override = { library_id: lib.id, asset_id: "one", categories: [], override_set: false };
  replies.set(item + "/review", () => ({ review }));
  replies.set(base + "/assets/review/batch", (method, body) => {
    expect(method).toBe("PATCH");
    const { asset_ids, ...fields } = body as Record<string,unknown>;
    expect(asset_ids).toEqual(["one"]);
    expect(Object.keys(fields)).toHaveLength(1);
    Object.assign(review, fields);
    return { updated_count: 1 };
  });
  replies.set(item + "/categories/override", (method, body) => {
    if (method === "PUT") Object.assign(override, body, { override_set: true });
    return { override };
  });
  reply(item + "/private", { ...photo, private: true });
  start("/photo/one");
  await screen.findByRole("button", { name: "Favourite" });
  press("Favourite");
  await waitFor(() => expect(review).toMatchObject({ favorite: true, rating: 3, note: "High tide" }));
  fireEvent.keyDown(window, { key: "i" });
  expect(await screen.findByText(photo.words)).toBeVisible();
  fireEvent.click(screen.getByText(en.ui.notesRatingAndCategories));
  await screen.findByLabelText(en.ui.note);
  field("Note", "High tide in spring");
  fireEvent.blur(screen.getByLabelText(en.ui.note));
  await waitFor(() => expect(review.note).toBe("High tide in spring"));
  await waitFor(() => expect(button("Rating 5")).toBeEnabled());
  press("Rating 5");
  await waitFor(() => expect(review).toMatchObject({ rating: 5, favorite: true, note: "High tide in spring" }));
  await waitFor(() => expect(button("nature")).toBeEnabled());
  press("nature");
  await waitFor(() => expect(override.categories).toEqual(["nature"]));
  press("Remove Sea");
  await screen.findByText(en.ui.removed);
  press("Move to Private");
  await screen.findByText(en.ui.movedToPrivate);
  expect(calls).toContainEqual({ path: item + "/private", method: "PUT", body: { private: true } });
});

it("supports magnification, touch gestures and recovery from an unavailable source", async () => {
  start("/photo/one");
  const img = await screen.findByAltText(titleOf(photo));
  const area = img.parentElement!;
  area.setPointerCapture = vi.fn();
  Object.defineProperties(img, {
    naturalWidth: { value: 2000 },
    naturalHeight: { value: 1200 },
    offsetWidth: { value: 1000 },
    offsetHeight: { value: 600 },
  });
  fireEvent.load(img);
  fireEvent.keyDown(window, { key: "1" });
  expect(screen.getByText(/^200%$/)).toBeVisible();
  press("Zoom in");
  expect(screen.getByText(/^250%$/)).toBeVisible();
  press("Zoom out");
  press("Fit photo");
  fireEvent.wheel(area, { deltaY: -100 });
  expect(button("Fit photo")).toBeVisible();
  const touch = { button: 0, pointerId: 1, pointerType: "touch", clientX: 90, clientY: 80 };
  fireEvent.pointerDown(area, touch);
  fireEvent.pointerMove(area, { ...touch, clientY: 30 });
  fireEvent.pointerDown(area, { ...touch, pointerId: 2, clientX: 180 });
  fireEvent.pointerMove(area, { ...touch, pointerId: 2, clientX: 210 });
  fireEvent.pointerCancel(area);
  fireEvent.keyDown(window, { key: "0" });
  fireEvent.error(img);
  expect(screen.getByRole("alert")).toHaveTextContent(/Check the drive/);
  press("Try again");
  expect(screen.getByAltText(titleOf(photo))).toBeVisible();
  fireEvent.pointerDown(area, touch);
  fireEvent.pointerUp(area, { ...touch, clientX: 10 });
  await waitFor(() => expect(location.pathname).toBe("/photo/two"));
});

it("keeps a read-only import running after its sheet closes", async () => {
  replies.set(base + "/sources", (method) =>
    method === "GET" ? { sources: [{ id: "camera", label: "USB drive" }] } : { id: "run1" },
  );
  reply(base + "/sources/run1", { id: "run1", status: "completed", imported: 17, skipped: 2, failed: 1 });
  start();
  await screen.findByRole("searchbox");
  press("Bring photos in");
  press(/An Immich library/);
  await screen.findByLabelText(en.ui.onThisComputer);
  field("On this computer", "camera");
  expect(screen.getByLabelText(en.ui.keepACopyHere)).not.toBeChecked();
  fireEvent.click(within(screen.getByRole("dialog")).getByRole("button", { name: "Bring photos in" }));
  await screen.findByText(/17 added 2 already here 1 missed/);
  expect(calls).toContainEqual({
    path: base + "/sources",
    method: "POST",
    body: { id: "camera", kind: "immich", keep_copy: false },
  });
  expect(sessionStorage.getItem("tarazed.import")).toBeNull();
});

it("moves only the chosen photo in a tidy group and preserves the undo action", async () => {
  reply(base + "/tidy", { groups: [{ assets: [photo, other], reason: "similar" }], next_cursor: "" });
  reply(base + "/assets/trash/batch", { updated_count: 1, lifecycle_state: "trashed" });
  start("/tidy");
  fireEvent.click(await screen.findByRole("button", { name: /Harbour Keep/ }));
  expect(button(/Coast Keep/)).toHaveAttribute("aria-pressed", "false");
  press("Trash 1");
  await screen.findByRole("button", { name: "Undo" });
  expect(calls).toContainEqual({
    path: base + "/assets/trash/batch",
    method: "POST",
    body: { asset_ids: ["one"] },
  });
});

it("makes a search into a live album and never deletes originals when removing it", async () => {
  const saved = {
    ...album,
    label: "Mei",
    query: "Mei",
    sort: "capture_desc",
    review_filters: {},
    structural_filters: {},
  };
  replies.set(base + "/saved-searches", (method) => (method === "GET" ? { saved_searches: [saved] } : saved));
  reply(base + "/saved-searches/trips", new Response(null, { status: 204 }));
  start("/?q=Mei");
  fireEvent.click(await screen.findByRole("button", { name: "Keep as an album" }));
  fireEvent.click(await screen.findByRole("link", { name: /Mei Fills itself/ }));
  fireEvent.click(await screen.findByRole("button", { name: "Album options" }));
  press("Remove album");
  expect(screen.getByText(/photos will stay/)).toBeVisible();
  press("Remove album");
  await waitFor(() => expect(location.pathname).toBe("/collections"));
  expect(calls.filter((c) => c.method === "DELETE").map((c) => c.path)).toEqual([base + "/saved-searches/trips"]);
});

it("accepts a dropped camera file in Photos and reports a partial import", async () => {
  const folder = {
    ...album,
    label: "From this device",
    settings: {
      recursive: true,
      max_depth: 0,
      preserve_hierarchy: true,
      suggest_categories_on_import: false,
      metadata_policy: "basic",
    },
  };
  replies.set(base + "/folders", (method) => (method === "GET" ? { folders: [] } : folder));
  replies.set(base + "/import", (_, body) => {
    const name = (body as FormData).get("relative_path");
    if (name === "damaged.png") return new Response("Corrupt image", { status: 422 });
    return { duplicate: false };
  });
  start();
  await screen.findByRole("searchbox");
  const files = ["new.jpg", "damaged.png"].map((name) => new File(["test"], name));
  fireEvent.drop(screen.getByRole("main"), { dataTransfer: { types: ["Files"], files } });
  fireEvent.click(await screen.findByRole("button", { name: /1 to look at/ }));
  expect(screen.getByRole("dialog")).toHaveTextContent(/damaged.png.*Corrupt image/);
  press("Close");
  press("Dismiss");
  expect(calls.filter((c) => c.path === base + "/import")).toHaveLength(2);
});

it("sends no file or library mutation when a guest drops a picture", async () => {
  reply("/access", { guest: true });
  start();
  await screen.findByRole("button", { name: "Leave guest view" });
  const files = [new File(["test"], "new.jpg")];
  const area = screen.getByRole("main");
  fireEvent.dragOver(area, { dataTransfer: { types: ["Files"], files } });
  fireEvent.drop(area, { dataTransfer: { types: ["Files"], files } });
  expect(calls.every((c) => c.method === "GET")).toBe(true);
  expect(screen.queryByRole("progressbar")).toBeNull();
});

it("recovers a temporary loss of access without discarding the current search, then clears on guest switch", async () => {
  const { queryClient } = start();
  const field = await screen.findByRole("searchbox");
  fireEvent.change(field, { target: { value: "sea" } });
  reply("/access", new Response("gateway", { status: 502 }));
  const refresh = () => act(() => queryClient.refetchQueries({ queryKey: ["access"] }));
  await refresh();
  expect(await screen.findByRole("alert")).toHaveTextContent("Connection lost");
  expect(screen.queryByRole("searchbox")).toBeNull();
  reply("/access", { mode: "personal_local", guest: false });
  press("Try again");
  expect(await screen.findByRole("searchbox")).toBe(field);
  expect(field).toHaveValue("sea");
  reply("/access", { mode: "personal_local", guest: true });
  await refresh();
  expect(await screen.findByRole("button", { name: "Leave guest view" })).toBeVisible();
  expect(screen.queryByRole("searchbox")).toBeNull();
  expect(queryClient.getQueryData(["libraries", false])).toBeUndefined();
});

it("rejects an incomplete access reply before library or Activity requests", async () => {
  reply("/access", { guest: "no" });
  start();
  expect(await screen.findByRole("alert")).toHaveTextContent("Incomplete reply");
  expect(calls.map(c => c.path)).toEqual(["/access"]);
});
