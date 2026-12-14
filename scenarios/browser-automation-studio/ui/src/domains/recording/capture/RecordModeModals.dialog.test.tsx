import { fireEvent, render, screen } from "@/test-utils";
import { useState } from "react";
import { vi } from "vitest";
import {
  ErrorDetailsModal,
  GenerateWorkflowModal,
  ReplayResultsModal,
} from "./RecordModeModals";
import type { ErrorDetails } from "./RecordModeBanners";

it("closes error details from the released responsive dialog", () => {
  const onClose = vi.fn();
  const error: ErrorDetails = {
    message: "Recording failed",
    timestamp: new Date("2026-01-01T00:00:00Z"),
    source: "recording",
  };
  render(<ErrorDetailsModal open error={error} onClose={onClose} />);

  fireEvent.click(screen.getByTestId("overlays.responsive-dialog.backdrop"));
  expect(onClose).toHaveBeenCalledOnce();
});

it("keeps workflow generation gated on a nonempty name", () => {
  const onGenerate = vi.fn();
  const Harness = () => {
    const [workflowName, setWorkflowName] = useState("");
    return (
      <GenerateWorkflowModal
        open
        workflowName={workflowName}
        onWorkflowNameChange={setWorkflowName}
        hasUnstableSelectors={false}
        actionCount={2}
        generateError={null}
        isLoading={false}
        onCancel={vi.fn()}
        onGenerate={onGenerate}
      />
    );
  };
  render(<Harness />);

  const generate = screen.getByRole("button", { name: "Generate" });
  expect(generate).toBeDisabled();
  fireEvent.change(screen.getByLabelText("Workflow Name"), { target: { value: "Checkout" } });
  expect(generate).toBeEnabled();
  fireEvent.click(generate);
  expect(onGenerate).toHaveBeenCalledOnce();
});

it("closes replay results from the released responsive dialog", () => {
  const onClose = vi.fn();
  render(
    <ReplayResultsModal
      open
      isReplaying
      replayResults={null}
      replayError={null}
      onClose={onClose}
    />,
  );

  expect(screen.getByText("Running test...")).toBeInTheDocument();
  fireEvent.click(screen.getByTestId("overlays.responsive-dialog.backdrop"));
  expect(onClose).toHaveBeenCalledOnce();
});
