import { cleanup, screen, waitFor } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";
import { photoLibraryClient as library } from "../api/photoLibrary";
import en from "../i18n/locales/en.json";
import { page } from "../test-utils/house";
import { Review } from "./Review";

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

function patchBody(init: RequestInit) {
  if (init.method !== "PATCH" || typeof init.body !== "string") throw new Error("Expected a partial review");
  return JSON.parse(init.body) as { asset_ids: string[]; favorite?: boolean; note?: string; rating?: number };
}

it("groups 402 favourites into three bounded writes without reading or replacing each review", async () => {
  const ids = Array.from({ length: 402 }, (_, index) => String(index));
  const batches: string[][] = [];
  vi.stubGlobal("fetch", (input: string, init: RequestInit) => {
    expect(input).toMatch(/\/assets\/review\/batch$/);
    const { asset_ids, ...fields } = patchBody(init);
    expect(fields).toEqual({ favorite: false });
    batches.push(asset_ids);
    return Promise.resolve(Response.json({ updated_count: asset_ids.length }));
  });
  await library.updateReviews("lib", ids, { favorite: false });
  expect(batches.map((batch) => batch.length)).toEqual([200, 200, 2]);
  expect(batches.flat()).toEqual(ids);
});

it("rejects an incomplete batch receipt", async () => {
  vi.stubGlobal("fetch", () => Promise.resolve(Response.json({ updated_count: 1 })));
  await expect(library.updateReviews("lib", ["a", "b"], { favorite: true })).rejects.toThrow(/incomplete batch/);
});

it("retains a failed note while rating and retrying, even if a favourite changed on another device", async () => {
  const state = {
    library_id: "lib",
    asset_id: "photo",
    rating: 0,
    favorite: false,
    review_state: "unreviewed",
    note: "",
  };
  const writes: ReturnType<typeof patchBody>[] = [];
  vi.stubGlobal("fetch", (url: string, init: RequestInit) => {
    if (url.endsWith("/categories/override"))
      return Promise.resolve(
        Response.json({ override: { library_id: "lib", asset_id: "photo", override_set: false, categories: [] } }),
      );
    if (url.endsWith("/review")) return Promise.resolve(Response.json({ review: state }));
    const patch = patchBody(init);
    writes.push(patch);
    if (writes.length === 1) {
      state.favorite = true;
      return Promise.resolve(new Response("Busy", { status: 503 }));
    }
    const { asset_ids, ...changes } = patch;
    Object.assign(state, changes);
    return Promise.resolve(Response.json({ updated_count: asset_ids.length }));
  });
  const { user, click } = page(<Review asset="photo" />);
  await user.click(screen.getByText(en.ui.notesRatingAndCategories));
  const note = await screen.findByLabelText(en.ui.note);
  await user.type(note, "River at dusk");
  await user.click(screen.getByRole("button", { name: /Rating 4/ }));
  await waitFor(() => expect(state.rating).toBe(4));
  expect(await screen.findByRole("alert")).toHaveTextContent(/note has not been saved/);
  expect(note).toHaveValue("River at dusk");
  await click(en.ui.tryAgain);
  await waitFor(() => expect(state.note).toBe("River at dusk"));
  expect(state).toMatchObject({ favorite: true, rating: 4 });
  expect(writes).toEqual([
    { asset_ids: ["photo"], note: "River at dusk" },
    { asset_ids: ["photo"], rating: 4 },
    { asset_ids: ["photo"], note: "River at dusk" },
  ]);
});
