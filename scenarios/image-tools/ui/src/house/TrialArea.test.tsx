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
  const context = () => ({ arc: vi.fn(), fill: vi.fn(), fillRect: vi.fn(), beginPath: vi.fn() });
  const preview = context();
  const output = context();
  vi.stubGlobal("PointerEvent", MouseEvent);
  vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockImplementation(function (this: HTMLCanvasElement) {
    return (this.isConnected ? preview : output) as unknown as CanvasRenderingContext2D;
  });
  vi.spyOn(HTMLCanvasElement.prototype, "toBlob").mockImplementation((fn) =>
    fn(new Blob(["mask"], { type: "image/png" })),
  );
  upload.mockResolvedValue({ ref: "selected" });
  const { container, click } = page(<TrialArea file={file} done={done} />);
  const image = await screen.findByRole("img");
  Object.defineProperties(image, { naturalWidth: { value: 3200 }, naturalHeight: { value: 2400 } });
  fireEvent.load(image);
  const canvas = container.querySelector("canvas");
  if (!canvas) throw new Error("Missing brush");
  canvas.setPointerCapture = vi.fn();
  canvas.getBoundingClientRect = () => new DOMRect(0, 0, 320, 240);
  expect(screen.getByRole("button", { name: /Use this area/ })).toBeDisabled();
  fireEvent.pointerDown(canvas, { clientX: 100, clientY: 115 });
  expect(preview.arc).toHaveBeenCalledWith(562.5, 646.875, 106.875, 0, Math.PI * 2);
  expect(preview.fill).toHaveBeenCalled();
  await click(/^Use this area$/);
  await waitFor(() => expect(done).toHaveBeenCalledWith("selected"));
  expect(output.arc).toHaveBeenCalledWith(1000, 1150, 190, 0, Math.PI * 2);
  expect(output.fill).toHaveBeenCalledOnce();
  expect(upload).toHaveBeenCalledOnce();
  expect(upload).toHaveBeenCalledWith(expect.any(Blob), expect.any(AbortSignal));
});
