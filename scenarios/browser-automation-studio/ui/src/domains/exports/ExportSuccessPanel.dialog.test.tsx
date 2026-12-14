import { fireEvent, render, screen } from "@/test-utils";
import { vi } from "vitest";
import { ExportSuccessPanel } from "./ExportSuccessPanel";
import type { Export } from "./store";

vi.mock("./store", () => ({
  useExportStore: () => ({ updateExport: vi.fn() }),
}));

it("closes the export summary through the released dialog frame", () => {
  const onClose = vi.fn();
  const export_: Export = {
    id: "exp-1",
    executionId: "run-1",
    name: "Checkout replay",
    format: "mp4",
    status: "completed",
    createdAt: new Date(),
    updatedAt: new Date(),
  };

  render(
    <ExportSuccessPanel
      export_={export_}
      onClose={onClose}
      onViewInLibrary={vi.fn()}
    />,
  );

  expect(screen.getByRole("dialog", { name: "Export Complete" })).toBeInTheDocument();
  fireEvent.click(screen.getByTestId("overlays.responsive-dialog.backdrop"));
  expect(onClose).toHaveBeenCalledOnce();
});
