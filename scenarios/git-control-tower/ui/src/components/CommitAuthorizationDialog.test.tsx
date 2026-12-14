import { create } from "@bufbuild/protobuf";
import { fireEvent, screen } from "@testing-library/react";
import { expect, test, vi } from "vitest";
import { MutationPreviewSchema } from "@vrooli/proto-types/git-control-tower/v1/human_control/human_control_pb";
import { CommitAuthorizationDialog, InlineCommitReview, type PendingCommitAuthorization } from "./CommitAuthorizationDialog";
import { renderWithProviders } from "../test-utils/renderWithProviders";

const pending: PendingCommitAuthorization = {
  message: "Keep the mobile approval flow",
  options: { conventional: false, amend: false },
  preview: create(MutationPreviewSchema, {
    repositoryId: "repo-1",
    repositoryPath: "/workspace/repo",
    operation: "repo.commit",
    branch: "main",
    expectedRevision: "revision-1",
    subjectDigest: "digest-1",
    stagedFiles: ["src/App.tsx"],
    fileCount: 1,
  }),
};

test("renders commit authorization as the shared narrow-viewport sheet", () => {
  const onClose = vi.fn();
  const onConfirm = vi.fn();
  renderWithProviders(
    <CommitAuthorizationDialog
      pending={pending}
      activeRepositoryId="repo-1"
      isAuthorizing={false}
      skipPrecommit={false}
      dontAskAgain={false}
      showPrecommitOption
      onSkipPrecommitChange={vi.fn()}
      onDontAskAgainChange={vi.fn()}
      onConfirm={onConfirm}
      onClose={onClose}
    />,
  );

  const dialog = screen.getByTestId("commit-authorization-dialog");
  expect(dialog).toHaveAttribute("role", "dialog");
  expect(dialog.parentElement).toHaveAttribute("data-presentation", "sheet");
  expect(screen.getByText("Keep the mobile approval flow")).toBeVisible();

  fireEvent.click(screen.getByTestId("confirm-commit-authorization"));
  expect(onConfirm).toHaveBeenCalledOnce();
  fireEvent.click(screen.getByTestId("commit-authorization-dialog.grabber"));
  expect(onClose).toHaveBeenCalledOnce();
});

test("prevents approval when the selected repository changed after preview", () => {
  renderWithProviders(
    <CommitAuthorizationDialog
      pending={pending}
      activeRepositoryId="repo-2"
      isAuthorizing={false}
      skipPrecommit={false}
      dontAskAgain={false}
      showPrecommitOption
      onSkipPrecommitChange={vi.fn()}
      onDontAskAgainChange={vi.fn()}
      onConfirm={vi.fn()}
      onClose={vi.fn()}
    />,
  );

  expect(screen.getByRole("alert")).toHaveTextContent("selected repository changed");
  expect(screen.getByTestId("confirm-commit-authorization")).toBeDisabled();
});

test("inline review focuses the snapshot, retains exact details and disables a stale repository", () => {
  const onConfirm = vi.fn();
  const props = {
    pending,
    isAuthorizing: false,
    skipPrecommit: false,
    dontAskAgain: false,
    showPrecommitOption: true,
    onSkipPrecommitChange: vi.fn(),
    onDontAskAgainChange: vi.fn(),
    onConfirm,
    onClose: vi.fn(),
  };
  const view = renderWithProviders(<InlineCommitReview {...props} activeRepositoryId="repo-1" />);
  expect(screen.getByRole("heading", { name: "Confirm this commit" })).toHaveFocus();
  expect(screen.getByText("src/App.tsx")).not.toBeVisible();
  fireEvent.click(screen.getByText("Review 1 staged file"));
  expect(screen.getByText("src/App.tsx")).toBeVisible();
  expect(screen.getByText(/Digest digest-1/)).toBeVisible();
  view.rerender(<InlineCommitReview {...props} activeRepositoryId="repo-2" />);
  expect(screen.getByRole("alert")).toHaveTextContent("selected repository changed");
  expect(screen.getByTestId("confirm-commit-authorization")).toBeDisabled();
  fireEvent.click(screen.getByTestId("confirm-commit-authorization"));
  expect(onConfirm).not.toHaveBeenCalled();
});
