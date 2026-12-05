import { create } from "@bufbuild/protobuf";
import { MealImportSchema, type MealImport } from "@vrooli/proto-types/nutrition-planner/v1/capture/capture_pb";
import { act, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { i18n } from "../../i18n";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import { SourceImport } from "./SourceImport";

const capture = vi.hoisted(() => ({
  stageMealImport: vi.fn(),
  getMealImport: vi.fn(),
  runMealImport: vi.fn(),
  cancelMealImport: vi.fn(),
}));
vi.mock("../../api/capture", () => capture);

const copy = strings.capture.sourceImport;
const address = "https://recipes.example/lentils";
const staged = create(MealImportSchema, { id: "import-1", sourceKind: "url", sourceName: address, state: "queued" });
const ready = create(MealImportSchema, {
  id: staged.id, sourceKind: "url", sourceName: address, state: "waiting_for_review", attempts: 1, originalText: "Saved excerpt",
  finalUrl: "https://recipes.example/lentils-print",
  proposal: { name: "Lentil bowls", ingredients: [{ sourceLine: "1 cup lentils" }] },
});

function renderSource(props: Partial<Parameters<typeof SourceImport>[0]> = {}) {
  const onApply = vi.fn();
  const app = renderWithProviders(<SourceImport workspaceId="w1" title="" notes="" url={address} disabled={false} onApply={onApply} {...props} />);
  return { ...app, onApply };
}

describe("Recipe source import", () => {
  beforeEach(async () => {
    await i18n.changeLanguage("en");
    vi.resetAllMocks();
    localStorage.clear();
  });
  afterEach(() => vi.unstubAllGlobals());

  it("polls a resumed running job for its ready-to-review snapshot without starting another attempt", async () => {
    localStorage.setItem("nooch:meal-import:w1", staged.id);
    capture.getMealImport.mockResolvedValueOnce({ ...staged, state: "running", attempts: 1 }).mockResolvedValueOnce(ready);
    renderSource();
    expect(await screen.findByText(i18n.t(copy.reading))).toBeInTheDocument();
    expect(await screen.findByRole("group", { name: i18n.t(copy.review) }, { timeout: 2200 })).toBeInTheDocument();
    expect(screen.getByText(i18n.t(copy.fetchedFrom), { exact: false })).toHaveTextContent(ready.finalUrl);
    expect(capture.getMealImport).toHaveBeenCalledTimes(2);
    expect(capture.getMealImport).toHaveBeenNthCalledWith(2, "w1", staged.id, expect.any(AbortSignal));
    expect(capture.runMealImport).not.toHaveBeenCalled();
  });

  it("retains pasted notes after a transport failure and reuses the staged attempt", async () => {
    const user = userEvent.setup();
    const notes = "# Lentils\n\n## Ingredients\n1 cup lentils";
    const notesJob = { ...staged, sourceKind: "notes", sourceName: "Pasted notes", originalText: notes };
    capture.stageMealImport.mockResolvedValue(notesJob);
    capture.runMealImport.mockRejectedValueOnce(new Error("Capture is busy")).mockResolvedValueOnce({
      ...notesJob, state: "failed", attempts: 1, errorCode: "interrupted",
    });
    renderSource({ notes, url: "" });
    await user.click(screen.getByText(i18n.t(copy.title)));
    await user.click(screen.getByRole("button", { name: i18n.t(copy.reviewNotes) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Capture is busy");
    expect(capture.stageMealImport).toHaveBeenCalledWith("w1", { case: "notes", value: notes }, expect.any(AbortSignal));
    await user.click(screen.getByRole("button", { name: i18n.t(copy.read) }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Reading was interrupted.");
    expect(capture.runMealImport).toHaveBeenNthCalledWith(2, "w1", staged.id, 0, expect.any(AbortSignal));
    expect(capture.stageMealImport).toHaveBeenCalledTimes(1);
    expect(screen.getByRole("button", { name: i18n.t(copy.retry) })).toBeEnabled();
  });

  it("cancels the active attempt, ignores its late result and retries the documented attempt", async () => {
    const user = userEvent.setup();
    let deliverLateReview: ((value: MealImport) => void) | undefined;
    capture.stageMealImport.mockResolvedValue(staged);
    capture.runMealImport
      .mockImplementationOnce(() => new Promise<MealImport>((resolve) => { deliverLateReview = resolve; }))
      .mockResolvedValueOnce({ ...ready, attempts: 2 });
    capture.getMealImport.mockResolvedValue({ ...staged, state: "running", attempts: 1 });
    capture.cancelMealImport.mockResolvedValue({ ...staged, state: "canceled", attempts: 1 });
    const { onApply } = renderSource();
    await user.click(screen.getByText(i18n.t(copy.title)));
    await user.click(screen.getByRole("button", { name: i18n.t(copy.readLink) }));
    await user.click(await screen.findByRole("button", { name: i18n.t(copy.cancel) }));
    expect(await screen.findByText(i18n.t(copy.canceled))).toBeInTheDocument();
    expect(capture.runMealImport.mock.calls[0]?.[3].aborted).toBe(true);
    expect(capture.cancelMealImport).toHaveBeenCalledWith("w1", staged.id, 1, expect.any(AbortSignal));
    await act(() => { deliverLateReview?.(ready); return Promise.resolve(); });
    expect(screen.queryByRole("group", { name: i18n.t(copy.review) })).not.toBeInTheDocument();
    expect(onApply).not.toHaveBeenCalled();
    await user.click(screen.getByRole("button", { name: i18n.t(copy.retry) }));
    expect(await screen.findByRole("group", { name: i18n.t(copy.review) })).toBeInTheDocument();
    expect(capture.runMealImport).toHaveBeenNthCalledWith(2, "w1", staged.id, 1, expect.any(AbortSignal));
  });

  it("requires explicit review of photo fields and releases the browser preview when closed", async () => {
    const user = userEvent.setup();
    const createObjectURL = vi.fn(() => "blob:photo");
    const revokeObjectURL = vi.fn();
    vi.stubGlobal("URL", class extends URL {
      static createObjectURL = createObjectURL;
      static revokeObjectURL = revokeObjectURL;
    });
    const file = new File([new Uint8Array([0, 1, 2])], "recipe.jpg", { type: "image/jpeg" });
    Object.defineProperty(file, "arrayBuffer", { value: () => Promise.resolve(new Uint8Array([0, 1, 2]).buffer) });
    capture.stageMealImport.mockResolvedValue({ ...staged, sourceKind: "image", sourceName: "recipe.jpg" });
    capture.runMealImport.mockResolvedValue({ ...ready, sourceKind: "image", sourceName: "recipe.jpg", finalUrl: "" });
    const { onApply, unmount } = renderSource({ url: "" });
    await user.click(screen.getByText(i18n.t(copy.title)));
    await user.upload(screen.getByLabelText(i18n.t(copy.attachment)), file);

    const review = await screen.findByRole("group", { name: i18n.t(copy.review) });
    expect(screen.getByRole("img", { name: i18n.t(copy.photoAlt) })).toHaveAttribute("src", "blob:photo");
    const title = within(review).getByRole("checkbox", { name: i18n.t(strings.capture.useTitle, { title: "Lentil bowls" }) });
    const ingredient = within(review).getByRole("checkbox", { name: "1 cup lentils" });
    expect(title).not.toBeChecked();
    expect(ingredient).not.toBeChecked();
    await user.click(title);
    await user.click(ingredient);
    await user.click(within(review).getByRole("button", { name: i18n.t(strings.capture.useSelected) }));
    expect(onApply).toHaveBeenCalledWith(expect.objectContaining({ title: "Lentil bowls", ingredients: ["1 cup lentils"] }));
    unmount();
    expect(revokeObjectURL).toHaveBeenCalledWith("blob:photo");
  });

  it("rejects an oversized file before uploading its data", async () => {
    const user = userEvent.setup();
    const file = new File([new Uint8Array(24001)], "recipe.txt", { type: "text/plain" });
    renderSource();
    await user.click(screen.getByText(i18n.t(copy.title)));
    await user.upload(screen.getByLabelText(i18n.t(copy.attachment)), file);
    expect(await screen.findByRole("alert")).toHaveTextContent("Choose a text file up to 24 KB or a photo up to 2 MB.");
    expect(capture.stageMealImport).not.toHaveBeenCalled();
  });

  it("keeps a restored URL proposal separate from a newer source link", async () => {
    const user = userEvent.setup();
    localStorage.setItem("nooch:meal-import:w1", staged.id);
    capture.getMealImport.mockResolvedValue(ready);
    const { onApply } = renderSource({ url: "https://recipes.example/new-source", title: "Current meal" });
    const review = await screen.findByRole("group", { name: i18n.t(copy.review) });
    expect(within(review).getByText(/The draft has a different source URL/)).toBeInTheDocument();
    const apply = within(review).getByRole("button", { name: i18n.t(strings.capture.useSelected) });
    expect(apply).toBeDisabled();
    await user.click(apply);
    expect(onApply).not.toHaveBeenCalled();
  });
});
