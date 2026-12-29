import { fireEvent, screen, waitFor } from "@testing-library/react";
import { Route, Routes, useLocation, useNavigate } from "react-router-dom";
import { expect, it, vi } from "vitest";
import { stepsApi } from "../api/steps";
import { page } from "../test-utils/house";
import { button, photo, setupStudio } from "../test-utils/studio";
import { PhotoPicker } from "../studio/PhotoPicker";
import { StudioPage } from "../studio/StudioPage";
import { getPhoto, type Photo } from "./data";
import { Photos } from "./Photos";
import { Viewer } from "./Viewer";

const db = setupStudio();
const galleryPath = "/?q=coast&year=2026";
function Address() {
  const location = useLocation();
  const navigate = useNavigate();
  return (
    <>
      <span>{location.pathname + location.search}</span>
      <button onClick={() => void navigate(-1)}>History back</button>
    </>
  );
}

function start(phone: boolean, second: Partial<Photo> = {}) {
  vi.spyOn(HTMLElement.prototype, "clientWidth", "get").mockReturnValue(phone ? 390 : 1080);
  HTMLElement.prototype.scrollIntoView = vi.fn();
  vi.mocked(getPhoto).mockImplementation((_lib, id) =>
    Promise.resolve(id === "two" ? { ...photo, id, relative_path: "Second.png", ...second } : photo),
  );
  return page(
    <>
      <Address />
      <Routes>
        <Route path="/" element={<Photos />} />
        <Route path="/photo/:id" element={<Viewer />} />
        <Route path="/studio/:id" element={<StudioPage />} />
      </Routes>
    </>,
    galleryPath,
    { phone },
  );
}

it.each([false, true])(
  "takes both chosen photos into face swap and returns to the search (phone %s)",
  async (phone) => {
    const { click } = start(phone, { result_ref: "out/finished" });
    await click("Choose photos");
    await click("the hill");
    await click("Second");
    expect(button("Choose the hill")).toHaveTextContent("1");
    expect(button("Choose Second")).toHaveTextContent("2");
    expect(button("Collage")).toBeEnabled();
    await click("Add to");
    await click("Close");
    await click("Swap a face");
    await screen.findByRole("button", { name: "Switch photos" });
    await waitFor(() =>
      expect(db.picture.steps[0]).toMatchObject({ tool: "face_swap", reference_ref: "out/finished" }),
    );
    expect(db.picture.photo_id).toBe("hill");
    expect(stepsApi.render).not.toHaveBeenCalled();
    await screen.findByText(/^\/studio\/hill\?picture=p$/);
    await click("Back");
    expect(await screen.findByRole("button", { name: "the hill" })).toHaveFocus();
    expect(screen.getByRole("searchbox")).toHaveValue("coast");
    expect(screen.getByText(galleryPath)).toBeVisible();
  },
);

it.each([{ cover: true }, { private: true }])(
  "checks the second photo again before offering its face (%j)",
  async (second) => {
    const { click } = start(false, { ...second, result_ref: "out/hidden" });
    await click("Choose the hill");
    await click("Second");
    await click("Swap a face");
    await screen.findByRole("button", { name: "One of your photos" });
    await waitFor(() => expect(db.picture.steps[0]?.tool).toBe("face_swap"));
    expect(db.picture.steps[0]?.reference_ref).toBeUndefined();
    expect(screen.queryByRole("button", { name: "Switch photos" })).toBeNull();
    expect(document.querySelector('img[src*="hidden"]')).toBeNull();
  },
);

it("retraces the viewer after an edit, and Done returns directly to the filtered gallery", async () => {
  const { click } = start(false);
  await click("Months");
  await click("the hill");
  await click("Edit");
  await click("Light");
  fireEvent.change(screen.getByRole("slider", { name: "Brightness" }), { target: { value: 24 } });
  await click("Back");
  await screen.findByText(/^\/photo\/hill$/);
  await click("Edit");
  await click("Done");
  expect(await screen.findByRole("button", { name: "the hill" })).toHaveFocus();
  expect(button("Months")).toHaveAttribute("aria-pressed", "true");
  expect(screen.getByText(galleryPath)).toBeVisible();
});

it("reviews only the selected batch in its original order, with covered, private and removed photos excluded by default", async () => {
  const choose = vi.fn();
  vi.mocked(getPhoto).mockImplementation((_libraryId, id) =>
    Promise.resolve({
      ...photo,
      id,
      relative_path: id + ".png",
      cover: id === "hidden",
      private: id === "private",
      lifecycle_state: id === "removed" ? "trashed" : "active",
    }),
  );
  const { click } = page(
    <PhotoPicker
      multiple
      review
      omit="hill"
      restrict={["hill", "third", "hidden", "two", "private", "removed"]}
      choose={choose}
      onClose={vi.fn()}
    />,
  );
  expect(await screen.findByRole("button", { name: "third" })).toHaveTextContent("1");
  expect(button("Second")).toHaveTextContent("2");
  expect(screen.queryByRole("img", { name: /hidden|private|removed/ })).toBeNull();
  expect(choose).not.toHaveBeenCalled();
  await click("Show this photo");
  expect(button("hidden")).toHaveAttribute("aria-pressed", "false");
  await click("Choose");
  expect(choose).toHaveBeenCalledWith(["third", "two"]);
  await click("hidden");
  expect(button("hidden")).toHaveTextContent("3");
  await click("Choose");
  expect(choose).toHaveBeenLastCalledWith(["third", "two", "hidden"]);
  expect(vi.mocked(getPhoto).mock.calls.map((call) => call[1])).toEqual(["third", "hidden", "private", "removed"]);
});

it("cancels outstanding batch reads and stops queued lookups when review closes", async () => {
  const pending: AbortSignal[] = [];
  vi.mocked(getPhoto).mockImplementation(
    (_libraryId, _id, signal) =>
      new Promise((_resolve, reject) => {
        if (signal) {
          pending.push(signal);
          signal.addEventListener("abort", () => reject(new Error("cancelled")));
        }
      }),
  );
  const { unmount } = page(
    <PhotoPicker multiple review restrict={["a", "b", "c", "d", "e", "f"]} choose={vi.fn()} onClose={vi.fn()} />,
  );
  await waitFor(() => expect(pending.length).toBe(4));
  expect(button("Choose")).toBeDisabled();
  unmount();
  await waitFor(() => expect(pending.every((s) => s.aborted)).toBe(true));
  expect(getPhoto).toHaveBeenCalledTimes(4);
});

it("restores the search, density and focus with the browser's own Back action", async () => {
  const { click } = start(false);
  await click("Months");
  await click("the hill");
  await screen.findByRole("button", { name: "Edit" });
  await click("History back");
  expect(await screen.findByRole("button", { name: "the hill" })).toHaveFocus();
  expect(button("Months")).toHaveAttribute("aria-pressed", "true");
  expect(screen.getByText(galleryPath)).toBeVisible();
});

it("keeps file names and search hints off covered gallery tiles", async () => {
  vi.stubGlobal(
    "fetch",
    vi.fn(() =>
      Promise.resolve(
        Response.json({
          next_cursor: "",
          assets: [
            { ...photo, cover: true, things: ["hidden label"] },
            { ...photo, id: "open", relative_path: "open.png", things: ["visible label"] },
          ],
        }),
      ),
    ),
  );
  start(false);
  await screen.findByRole("button", { name: "visible label" });
  expect(screen.queryByRole("button", { name: "hidden label" })).toBeNull();
  expect(screen.queryByRole("button", { name: "the hill" })).toBeNull();
  expect(button("Photo").querySelector("img")).toBeNull();
});
