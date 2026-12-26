import { fireEvent, screen, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";
import { page } from "../test-utils/house";
import { TrialArea } from "./TrialArea";

const upload = vi.hoisted(() => vi.fn());
vi.mock("../api/steps", () => ({ stepsApi: { upload } }));
const revoke = vi.fn();
const file = new File(["photo"], "cup.png", { type: "image/png" });

beforeEach(() => {
  vi.stubGlobal(
    "URL",
    class extends URL {
      static createObjectURL = vi.fn(() => "blob:preview");
      static revokeObjectURL = revoke;
    },
  );
});
afterEach(() => {
  vi.restoreAllMocks();
  vi.unstubAllGlobals();
  vi.clearAllMocks();
});

it("loads a local preview only and frees it on failure", async () => {
  const { unmount } = page(<TrialArea file={file} done={vi.fn()} />);
  const img = await screen.findByRole("img", { name: file.name });
  expect(img).toHaveAttribute("src", "blob:preview");
  fireEvent.error(img);
  expect(screen.getByRole("alert")).toHaveTextContent(/could not be loaded/);
  expect(upload).not.toHaveBeenCalled();
  unmount();
  expect(revoke).toHaveBeenCalledWith("blob:preview");
});

it("a single tap paints a round area in both the preview and uploaded mask", async () => {
  const done = vi.fn();
  const arc = vi.fn();
  const fill = vi.fn();
  const ctx = { arc, fill, fillRect: vi.fn(), beginPath: vi.fn() };
  vi.stubGlobal("PointerEvent", MouseEvent);
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(ctx as unknown as CanvasRenderingContext2D);
  vi.spyOn(HTMLCanvasElement.prototype, "toBlob").mockImplementation((fn) =>
    fn(new Blob(["mask"], { type: "image/png" })),
  );
  upload.mockResolvedValue({ ref: "selected" });
  const { container, click } = page(<TrialArea file={file} done={done} />);
  const image = await screen.findByRole("img");
  Object.defineProperties(image, { naturalWidth: { value: 640 }, naturalHeight: { value: 480 } });
  fireEvent.load(image);
  const canvas = container.querySelector("canvas");
  if (!canvas) throw new Error("Missing brush");
  canvas.setPointerCapture = vi.fn();
  canvas.getBoundingClientRect = () => new DOMRect(0, 0, 320, 240);
  expect(screen.getByRole("button", { name: /Use this area/ })).toBeDisabled();
  fireEvent.pointerDown(canvas, { clientX: 100, clientY: 115 });
  expect(arc).toHaveBeenCalledWith(200, 230, 38, 0, Math.PI * 2);
  await click(/^Use this area$/);
  await waitFor(() => expect(done).toHaveBeenCalledWith("selected"));
  expect(arc).toHaveBeenCalledTimes(2);
  expect(fill).toHaveBeenCalledTimes(2);
  expect(upload).toHaveBeenCalledOnce();
  expect(upload).toHaveBeenCalledWith(expect.any(Blob));
});
