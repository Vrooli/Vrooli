import { create } from "@bufbuild/protobuf";
import { fireEvent, screen } from "@testing-library/react";
import { ListMovedCommitsResponseSchema, ReleaseDeskSchema } from "@vrooli/proto-types/git-control-tower/v1/release/release_pb";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { renderWithProviders } from "../../test-utils/renderWithProviders";
import { MovedBanner } from "./ReleaseDeskHeader";
import { CHOOSE_DESK, ReleaseDeskWorkspace } from "./ReleaseDeskWorkspace";
import * as api from "./api";

const branches = vi.hoisted(() => vi.fn());
vi.mock("../../lib/hooks", () => ({ useBranches: branches }));
vi.mock("./api", async (load) => ({ ...await load<typeof import("./api")>(), listDesks: vi.fn(), listMovedCommits: vi.fn() }));

beforeEach(() => {
  vi.mocked(api.listDesks).mockResolvedValue([]);
});

const chooser = () => <ReleaseDeskWorkspace repoId="repo" deskParam={CHOOSE_DESK} onDeskChange={vi.fn()} onExit={vi.fn()} isMobile />;

describe("Release Desk entry", () => {
  it("selects real local refs on detached HEAD and reconciles deleted refs", () => {
    const data = (names: string[]) => ({ data: { current: "HEAD", locals: names.map(name => ({ name })) } });
    branches.mockReturnValue(data(["feature", "main"]));
    const { rerender } = renderWithProviders(chooser());
    expect(screen.getByRole("heading")).toHaveFocus();
    expect(screen.getByLabelText("Base branch")).toHaveValue("main");
    expect(screen.getByLabelText("Head branch")).toHaveValue("feature");
    expect(screen.getByTestId("release-open")).toBeEnabled();
    branches.mockReturnValue(data(["main"]));
    rerender(chooser());
    expect(screen.getByText(/This repository has one/)).toBeVisible();
    expect(screen.getByTestId("release-open")).toBeDisabled();
  });

  it("lets a user retry each failed chooser read", async () => {
    const refetch = vi.fn();
    branches.mockReturnValue({ isError: true, error: new Error("branch error"), refetch });
    vi.mocked(api.listDesks).mockRejectedValueOnce(new Error("list error"));
    renderWithProviders(chooser());
    fireEvent.click(screen.getByRole("button", { name: "Retry branches" }));
    fireEvent.click(await screen.findByRole("button", { name: "Retry earlier desks" }));
    expect(refetch).toHaveBeenCalledOnce();
    expect(api.listDesks).toHaveBeenCalledTimes(2);
  });

  it("offers Keep pinned for a missing mobile branch", () => {
    const desk = create(ReleaseDeskSchema, { movement: { detail: "Branch is missing" } });
    renderWithProviders(<MovedBanner desk={desk} deskRef={{ repositoryId: "repo", deskId: "desk" }} headRef="feature" busy={null} run={vi.fn()} compact />);
    fireEvent.click(screen.getByRole("button", { name: "Keep pinned" }));
    expect(screen.queryByText("Branch is missing")).toBeNull();
  });

  it("retries moved commits and discards expanded details when pins change", async () => {
    vi.mocked(api.listMovedCommits).mockRejectedValueOnce(new Error("commit error")).mockResolvedValue(create(ListMovedCommitsResponseSchema, { commits: [{ commit: "bbbb", title: "New change" }] }));
    const banner = (pinnedHead: string) => <MovedBanner desk={create(ReleaseDeskSchema, { movement: { moved: true, pinnedHead, currentHead: "bbbb", newCommits: 1 } })} deskRef={{ repositoryId: "repo", deskId: "desk" }} headRef="feature" busy={null} run={vi.fn()} />;
    const { rerender } = renderWithProviders(banner("aaaa"));
    fireEvent.click(screen.getByRole("button", { name: "Details" }));
    fireEvent.click(await screen.findByRole("button", { name: "Retry commits" }));
    expect(await screen.findByText("New change")).toBeVisible();
    rerender(banner("cccc"));
    expect(screen.queryByText("New change")).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Details" }));
    expect(api.listMovedCommits).toHaveBeenCalledTimes(3);
  });
});
