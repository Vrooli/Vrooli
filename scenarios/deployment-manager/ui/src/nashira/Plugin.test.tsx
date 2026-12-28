import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { it, expect, vi, afterEach } from "vitest";
import { Plugin } from "./Plugin";
import { request, readShops } from "./shops";
import { checkReleaseGate, listApprovals, decideApproval } from "../lib/api";

vi.mock("./shops", () => ({ request: vi.fn(), readShops: vi.fn() }));
vi.mock("../lib/api", () => ({
  checkReleaseGate: vi.fn(),
  listApprovals: vi.fn(),
  decideApproval: vi.fn(),
}));
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});
const profile = {
  scenario: "system-monitor",
  name: "Vega",
  version: 1,
  id: "personal",
  tiers: [2],
};
const draft = {
  id: "0123456789abcdef",
  version: "1.0.0",
  source_revision: "a".repeat(40),
  digest: "sha256:" + "b".repeat(64),
  checked_at: "2026-12-26T18:23:00Z",
  rehearsed: true,
  conformant: true,
};
const base = {
  scenario: profile.scenario,
  tool: "vega-snapshot",
  version: "1.0.0",
  service_client: true,
  profile_version: 1,
  eligible: true,
  linked: false,
};
const ready = {
  ...base,
  profile_version: 2,
  candidate: draft,
  manager_configured: true,
  signing_configured: true,
  provenance_configured: true,
  scanner_configured: true,
  coordinate: "https://registry.example/v2/team/tool/manifests/stable",
  profile_configured: true,
};
function mount() {
  renderWithProviders(<Plugin profile={profile} back={() => {}} />);
}
it("does not offer composition until the declaration is eligible", async () => {
  vi.mocked(request).mockResolvedValueOnce({
    ...base,
    eligible: false,
    blocker: "PLG-DECL-SOURCE",
  });
  mount();
  await screen.findByText(/Add a plugin declaration/);
  expect(screen.queryByText("Make local package")).toBeNull();
  expect(readShops).not.toHaveBeenCalled();
});
it("uses the requested server commit only after the operator starts packaging", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce(base)
    .mockResolvedValueOnce({ commit: draft.source_revision })
    .mockResolvedValueOnce(ready);
  mount();
  fireEvent.click(await screen.findByText("Use latest commit"));
  await screen.findByDisplayValue(draft.source_revision);
  expect(request).toHaveBeenLastCalledWith("shops/source");
  expect(request).toHaveBeenCalledTimes(2);
  fireEvent.click(screen.getByText("Make release package"));
  await screen.findByText("Download private package");
  expect(request).toHaveBeenLastCalledWith(
    "shops/dir/preparation?app=system-monitor&profile=personal",
    {
      action: "compose",
      source_revision: draft.source_revision,
      expected_version: 1,
    },
  );
});
it("prevents duplicate composition and recovers a timed-out package from the saved profile", async () => {
  let failed: ((error: Error) => void) | undefined;
  vi.mocked(request)
    .mockResolvedValueOnce(base)
    .mockImplementationOnce(
      () =>
        new Promise((_resolve, reject) => {
          failed = reject;
        }),
    )
    .mockResolvedValueOnce({
      ...base,
      candidate: { ...draft, source_revision: "working-tree" },
    });
  mount();
  fireEvent.click(await screen.findByText("Make local package"));
  await screen.findByText(/Packaging files/);
  expect(screen.queryByText("Make local package")).toBeNull();
  expect(request).toHaveBeenLastCalledWith(
    "shops/dir/preparation?app=system-monitor&profile=personal",
    { action: "compose", source_revision: "", expected_version: 1 },
  );
  failed?.(new Error("Packager timeout"));
  fireEvent.click(await screen.findByText("Try again"));
  await screen.findByText("Working copy · local test only");
  expect(screen.queryByText(/Verify evidence and link/)).toBeNull();
  const file = screen.getByRole("link", {
    name: "Download private package",
  }) as HTMLAnchorElement;
  const query = new URL(file.href).searchParams;
  expect(query.get("download")).toBe(draft.id);
  expect(query.get("sha256")).toBe(draft.digest.slice(7));
  expect(request).toHaveBeenCalledTimes(3);
});
it("links the checked package and keeps human approval and publication separate", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce(ready)
    .mockResolvedValueOnce({
      ...ready,
      candidate: {
        ...draft,
        attested: true,
        reported: true,
        source_verified: true,
      },
      linked: true,
    });
  vi.mocked(readShops).mockResolvedValue({ shops: [] });
  vi.mocked(checkReleaseGate).mockResolvedValue({
    profile_id: profile.id,
    git_commit_hash: draft.source_revision,
    ready: false,
    platforms: [],
    targets: [
      {
        target: { ramp: "scenario-to-plugin", platform: "tool", os: "linux" },
        evidence_run_id: draft.id,
        evidence_disposition: "DISPOSITION_PASSED",
        approval_status: "pending",
      },
    ],
  });
  vi.mocked(listApprovals).mockResolvedValue([
    {
      profile_id: profile.id,
      platform: "tool",
      git_commit_hash: draft.source_revision,
      status: "pending",
      id: "review",
      validation_id: draft.id,
      created_at: "",
      updated_at: "",
    },
  ]);
  mount();
  fireEvent.click(await screen.findByText("Verify evidence and link"));
  await screen.findByText("Hold to approve");
  await waitFor(() =>
    expect(request).toHaveBeenLastCalledWith(
      "shops/dir/preparation?app=system-monitor&profile=personal",
      {
        action: "qualify",
        expected_version: 2,
        source_revision: draft.source_revision,
        package_id: draft.id,
        digest: draft.digest,
        coordinate: ready.coordinate,
      },
    ),
  );
  fireEvent.click(screen.getByText("Hold to approve"));
  expect(decideApproval).not.toHaveBeenCalled();
  expect(request).toHaveBeenCalledTimes(2);
  expect(
    screen.getByRole("link", { name: /AI directories/ }).getAttribute("href"),
  ).toBe("?page=street&shop=dir&app=system-monitor&profile=personal");
});

it("does not reuse approval for a different package at the same commit", async () => {
  vi.mocked(request).mockResolvedValueOnce({
    ...ready,
    linked: true,
    candidate: {
      ...draft,
      attested: true,
      reported: true,
      source_verified: true,
    },
  });
  vi.mocked(readShops).mockResolvedValue({ shops: [] });
  vi.mocked(checkReleaseGate).mockResolvedValue({
    profile_id: profile.id,
    git_commit_hash: draft.source_revision,
    ready: true,
    platforms: [],
  });
  vi.mocked(listApprovals).mockResolvedValue([
    {
      profile_id: profile.id,
      platform: "tool",
      git_commit_hash: draft.source_revision,
      status: "approved",
      id: "review",
      validation_id: "old",
      created_at: "",
      updated_at: "",
    },
  ]);
  mount();
  await screen.findByText(/review for a different package/);
  expect(screen.queryByText(/Approved for release/)).toBeNull();
  expect(screen.queryByText("Hold to approve")).toBeNull();
});

it("requires signed provenance before treating a claimed commit as verified", async () => {
  vi.mocked(request)
    .mockResolvedValueOnce(ready)
    .mockResolvedValueOnce({
      ...ready,
      candidate: {
        ...draft,
        source_verified: false,
        blocker: "PLG-ATTEST-PROVENANCE",
      },
    });
  mount();
  await screen.findByText(/Commit supplied/);
  fireEvent.click(screen.getByText("Verify evidence and link"));
  await screen.findByText(/signed build record could not confirm/);
  expect(screen.queryByText(/Signed build record verified/)).toBeNull();
  expect(screen.queryByText("Request approval")).toBeNull();
  expect(checkReleaseGate).not.toHaveBeenCalled();
});
