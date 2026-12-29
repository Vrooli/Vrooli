import { useLocation, MemoryRouter } from "react-router-dom";
import { cleanup, fireEvent, screen, waitFor } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, beforeEach, it, expect, vi } from "vitest";
import { ReleaseReview } from "./ReleaseReview";
import { PhasePauses } from "./PhasePauses";

const f = vi.hoisted(() => ({
  start: vi.fn(),
  profiles: vi.fn(),
  reviews: vi.fn(),
  shops: vi.fn(),
  site: vi.fn(),
  build: vi.fn(),
  preset: vi.fn(),
  read: vi.fn(),
  request: vi.fn(),
  run: vi.fn(),
  operation: vi.fn(),
  release: vi.fn(),
}));
vi.mock("./builds", () => ({ getBuild: f.run, startBuild: f.build }));
vi.mock("./shops", () => ({ request: f.request, readShops: f.shops }));
vi.mock("./usePreset", () => ({ usePreset: () => ({ mutate: f.preset }) }));
vi.mock("../lib/api", () => ({
  listProfiles: f.profiles,
  getProfileLPBSConfig: f.site,
  startRelease: f.start,
  getReleaseOperation: f.operation,
  getRelease: f.release,
}));
vi.mock("../api/readiness", () => ({
  readinessApi: {
    listReviews: f.reviews,
    getReview: f.read,
  },
}));
const review = {
  reviewKey: "ready",
  status: "approved",
  identity: {
    scenario: "demo",
    profileId: "profile",
    candidateId: "candidate",
    candidateCommit: "abc",
    artifactDigest: "sha256:manifest",
    destinationRevisionId: "dest",
    authorizationEpoch: 1n,
    channel: "stable",
    targets: ["linux-x64"],
  },
};
const run = {
  id: "run",
  digest: "digest",
  scenario: "demo",
  platforms: ["linux"],
  version: "2.0.0",
  commit: "abc",
  finished_at: "2026-12-18",
  gaps: ["linux"],
  devices: {},
  tracks: [
    {
      name: "Linux",
      target: "linux-amd64",
      id: "linux",
      state: "completed",
      artifacts: [{ path: "linux.AppImage" }],
    },
    {
      id: "test-genie",
      job_id: "suite",
      state: "failed",
      steps: [
        { id: "unit", state: "failed" },
        { id: "docs", state: "skipped" },
      ],
    },
  ],
};
const profile = {
  scenario: "demo",
  id: "profile",
  tiers: [2],
  name: "Desktop",
};
beforeEach(() => {
  f.profiles.mockResolvedValue([profile]);
  f.site.mockResolvedValue({
    profile_id: "profile",
    lpbs_domain: "demo.example",
  });
  f.reviews.mockResolvedValue({ reviews: [review] });
  f.shops.mockResolvedValue({ shops: [] });
  f.run.mockResolvedValue(run);
});
afterEach(() => {
  cleanup();
  vi.resetAllMocks();
});
async function confirm() {
  f.run.mockResolvedValue(run);
  renderWithProviders(<ReleaseReview id="run" />);
  fireEvent.click(await screen.findByText("Continue with exceptions"));
  const publish = await screen.findByText("Publish anyway");
  expect(publish).toBeDisabled();
  fireEvent.click(screen.getByRole("checkbox"));
  await waitFor(() => expect(publish).toBeEnabled());
  fireEvent.click(publish);
}
it("keeps failed and skipped checks in a private decision and waits for owner receipts", async () => {
  f.read.mockResolvedValue(review);
  f.request
    .mockResolvedValueOnce({ key: "key" })
    .mockResolvedValue({ review: "ready", accepted: true });
  f.start.mockResolvedValue({ operation_id: "op" });
  f.operation.mockResolvedValue({
    operation_id: "op",
    release_id: "rel",
    profile_id: "profile",
    idempotency_key: "key",
    status: "complete",
  });
  f.release.mockResolvedValue({
    id: "rel",
    profile_id: "profile",
    git_commit_hash: "abc",
    release_version: "2.0.0",
    readiness_review_key: "ready",
    status: "published",
    channel: "stable",
    publication_receipts: [
      {
        target_id: "linux-x64",
        outcome: "published",
        candidate_id: "candidate",
        destination_revision_id: "dest",
        external_receipt: "record",
      },
    ],
    candidate_id: "candidate",
    destination_revision_id: "dest",
  });
  await confirm();
  expect(await screen.findByText("Published")).toBeVisible();
  expect(f.request).toHaveBeenCalledWith("builds/run/review", {
    accepted: true,
    digest: "digest",
    platforms: ["linux"],
    review: "ready",
  });
  expect(f.start).toHaveBeenCalledWith(
    "profile",
    expect.objectContaining({
      idempotency_key: "key",
      candidate_id: "candidate",
      release_version: "2.0.0",
      platforms: ["linux-x64"],
    }),
  );
  expect(f.start.mock.calls[0]?.[1]).not.toHaveProperty("release_notes");
});
it("rechecks approval before saving a decision", async () => {
  f.read.mockResolvedValue({ ...review, status: "superseded" });
  await confirm();
  expect(await screen.findByText(/approved candidate changed/)).toBeVisible();
  expect(f.start).not.toHaveBeenCalled();
  expect(f.request).not.toHaveBeenCalled();
});
it("does not waive a missing installer", async () => {
  f.run.mockResolvedValue({ ...run, tracks: run.tracks.slice(1) });
  renderWithProviders(<ReleaseReview id="run" />);
  expect(await screen.findByText("Blocked")).toBeVisible();
  expect(screen.queryByText("Continue with exceptions")).toBeNull();
});
it("offers live Test Genie catalog phases and resumes a paused phase", async () => {
  const response = { phases: ["unit"], active: {} };
  f.request
    .mockResolvedValueOnce(response)
    .mockResolvedValueOnce({ ...response, active: { unit: "2099-01-01" } })
    .mockResolvedValue(response);
  renderWithProviders(<PhasePauses app="demo" />);
  fireEvent.click(await screen.findByText(/Full suite/));
  fireEvent.click(screen.getByText("Pause unit"));
  fireEvent.click(await screen.findByText("Resume"));
  await waitFor(() =>
    expect(f.request).toHaveBeenLastCalledWith("build-pauses/demo", {
      phase: "unit",
      hours: 0,
    }),
  );
  expect(f.request).toHaveBeenCalledWith("build-pauses/demo", {
    phase: "unit",
    hours: 1,
  });
});

it("shows failed manual checks separately from missing coverage", async () => {
  f.run.mockResolvedValue({
    ...run,
    devices: { linux: ["laptop"] },
    tracks: run.tracks.map((t) =>
      t.id === "linux"
        ? { ...t, reports: [{ device: "laptop", passed: false }] }
        : t,
    ),
  });
  renderWithProviders(<ReleaseReview id="run" />);
  expect(await screen.findByText("Install or launch failed")).toBeVisible();
  expect(screen.queryByText("No device test")).toBeNull();
});

function Route() {
  const location = useLocation();
  const search = location.search;
  const state: unknown = location.state;
  return (
    <output data-testid="route">
      {search}
      {JSON.stringify(state)}
    </output>
  );
}
function openReview(search = "") {
  renderWithProviders(
    <MemoryRouter initialEntries={["/?page=review" + search]}>
      <ReleaseReview id="run" />
      <Route />
    </MemoryRouter>,
    { withoutRouter: true },
  );
  return screen.getByTestId("route");
}
it("passes only selected issues into the assignment and clears abandoned consent", async () => {
  const route = openReview();
  fireEvent.click(await screen.findByText("Continue with exceptions"));
  fireEvent.click(screen.getByRole("checkbox"));
  fireEvent.click(screen.getByText("Go back"));
  fireEvent.click(screen.getByText("Continue with exceptions"));
  expect(screen.getByRole("checkbox")).not.toBeChecked();
  fireEvent.click(screen.getByText("Go back"));
  fireEvent.click(screen.getByText("unit"));
  fireEvent.click(screen.getByText("docs"));
  fireEvent.click(screen.getByText("docs"));
  fireEvent.click(screen.getByText("Resolve 1"));
  expect(route).toHaveTextContent("page=agent&app=demo");
  expect(route).toHaveTextContent("unit · Test Genie · Failed");
  expect(route).not.toHaveTextContent("docs");
});
it("recovers a build read failure and follows a running build", async () => {
  f.run
    .mockRejectedValueOnce(Error("offline"))
    .mockResolvedValueOnce({ ...run, finished_at: null });
  const route = openReview();
  fireEvent.click(await screen.findByText("The street"));
  expect(route).toHaveTextContent("page=street");
  fireEvent.click(await screen.findByText("Retry"));
  fireEvent.click(await screen.findByText("Follow build"));
  expect(route).toHaveTextContent("page=building&id=run");
});
it("rechecks the recorded build and follows the new run", async () => {
  f.build.mockRejectedValueOnce(Error("Busy")).mockResolvedValue({ id: "new" });
  const route = openReview();
  fireEvent.click(await screen.findByText("Recheck"));
  await screen.findByText("Busy");
  fireEvent.click(screen.getByText("Recheck"));
  await waitFor(() => expect(route).toHaveTextContent("page=building&id=new"));
  expect(f.build).toHaveBeenCalledWith(run);
});
const clean = {
  ...run,
  gaps: [],
  tracks: [
    run.tracks[0],
    { id: "test-genie", state: "completed", job_id: "suite", steps: [] },
  ],
};
it("retries unavailable checks, then selects a profile and candidate explicitly", async () => {
  f.run.mockResolvedValue(clean);
  f.profiles
    .mockRejectedValueOnce(Error("offline"))
    .mockResolvedValue([{ ...profile, id: "alt", name: "Second" }, profile]);
  f.reviews
    .mockRejectedValueOnce(Error("offline"))
    .mockResolvedValueOnce({ reviews: [review], nextPageToken: "next" })
    .mockResolvedValue({
      reviews: [{ ...review, reviewKey: "second", status: "pending" }],
    });
  f.site.mockRejectedValueOnce(Error("offline"));
  openReview();
  fireEvent.click(await screen.findByText("Retry loading profiles"));
  fireEvent.change(await screen.findByLabelText("Release profile"), {
    target: { value: "profile" },
  });
  fireEvent.click(await screen.findByText("Retry release checks"));
  fireEvent.change(await screen.findByLabelText("Signed candidate"), {
    target: { value: "ready" },
  });
  expect(screen.getByText("Publish update")).toBeDisabled();
  fireEvent.click(await screen.findByText("Retry website lookup"));
  await waitFor(() => expect(screen.getByText("Publish update")).toBeEnabled());
  fireEvent.click(screen.getByText("Refresh candidates"));
  await waitFor(() => expect(f.reviews).toHaveBeenCalledTimes(4));
  expect(
    await screen.findByText(/View signed candidate · pending/),
  ).toBeVisible();
  expect(screen.queryByText("Publish update")).toBeNull();
});
it("offers a desktop preset for a first publication", async () => {
  f.run.mockResolvedValue(clean);
  f.profiles.mockResolvedValue([]);
  openReview();
  fireEvent.click(await screen.findByText("Create desktop profile"));
  expect(f.preset).toHaveBeenCalledWith("desktop");
});
it("excludes stale approvals and retries discovery of the signing destination", async () => {
  f.run.mockResolvedValue(clean);
  f.reviews.mockResolvedValue({
    reviews: [
      { ...review, identity: { ...review.identity, candidateCommit: "other" } },
    ],
  });
  f.shops.mockRejectedValueOnce(Error("offline")).mockResolvedValue({
    shops: [
      { id: "website", desktop_candidate: { blocker: "Requires signing" } },
    ],
  });
  openReview();
  fireEvent.click(await screen.findByText("Retry website setup"));
  await screen.findByText(/Requires signing/);
  expect(screen.queryByText("Publish update")).toBeNull();
});
it("withholds confirmation for a mismatched release or missing target receipt", async () => {
  f.operation.mockResolvedValue({
    operation_id: "op",
    release_id: "rel",
    profile_id: "profile",
    idempotency_key: "key",
    status: "complete",
  });
  f.request.mockResolvedValue({ review: "ready" });
  const release = {
    id: "rel",
    profile_id: "profile",
    git_commit_hash: "abc",
    release_version: "2.0.0",
    readiness_review_key: "ready",
    status: "published",
    candidate_id: "candidate",
    destination_revision_id: "dest",
  };
  f.release
    .mockResolvedValueOnce({ ...release, git_commit_hash: "different" })
    .mockResolvedValue(release);
  const route = openReview("&operation_id=op");
  await screen.findByText(/belongs to another release/);
  fireEvent.click(screen.getByText("Check status"));
  await screen.findByText(/Confirming publication/);
  fireEvent.click(screen.getByText("Check status"));
  await waitFor(() => expect(f.operation).toHaveBeenCalledTimes(3));
  expect(screen.queryByText("Published")).toBeNull();
  const last = screen.getAllByText("The street").pop();
  if (!last) throw new Error("Missing Street navigation");
  fireEvent.click(last);
  expect(route).toHaveTextContent("page=street");
});
it("allows a one-day pause of a chosen phase after recovering the catalog", async () => {
  f.request
    .mockRejectedValueOnce(Error("offline"))
    .mockResolvedValue({ phases: ["integration", "docs"], active: {} });
  renderWithProviders(<PhasePauses app="demo" />);
  fireEvent.click(await screen.findByText(/Check connection/));
  fireEvent.click(screen.getByText("Retry loading phases"));
  fireEvent.change(await screen.findByLabelText("Test phase"), {
    target: { value: "docs" },
  });
  fireEvent.change(screen.getByLabelText("Pause for"), {
    target: { value: "24" },
  });
  fireEvent.click(screen.getByText("Pause docs"));
  await waitFor(() =>
    expect(f.request).toHaveBeenCalledWith("build-pauses/demo", {
      phase: "docs",
      hours: 24,
    }),
  );
});

it("links a delegated failure to the exact test run and selected finding codes", async () => {
  f.run.mockResolvedValue({
    ...run,
    tracks: run.tracks.map((track) =>
      track.id !== "test-genie"
        ? track
        : {
            ...track,
            job_id: "run-4",
            findings: {
              unit: {
                errors: 2,
                blockers: 1,
                codes: ["TEST_EXECUTION_FAILURE"],
              },
              docs: { errors: 3, codes: ["OTHER"] },
            },
          },
    ),
  });
  const route = openReview();
  fireEvent.click(
    await screen.findByText("1 blocker · 2 errors · TEST_EXECUTION_FAILURE"),
  );
  fireEvent.click(screen.getByText("Resolve 1"));
  expect(route).toHaveTextContent("Test Genie run run-4");
  expect(route).toHaveTextContent(
    "unit · Test Genie · Failed · 1 blocker · 2 errors · TEST_EXECUTION_FAILURE",
  );
  expect(route).not.toHaveTextContent("OTHER");
});

it("puts failed checks first and preserves selection when expanding long reports", async () => {
  f.run.mockResolvedValue({
    ...run,
    tracks: [
      run.tracks[0],
      {
        id: "test-genie",
        state: "failed",
        job_id: "tg",
        steps: [
          ...Array.from({ length: 7 }, (_, index) => ({
            id: "skip-" + String(index),
            state: "skipped",
          })),
          { id: "contracts", state: "failed" },
          { id: "quality", state: "unavailable" },
        ],
        findings: { contracts: { errors: 2, codes: ["CONTRACT_CHANGE"] } },
      },
    ],
  });
  openReview();
  const check = await screen.findByRole("checkbox", { name: /contracts/ });
  expect(screen.getAllByRole("checkbox")[0]).toBe(check);
  expect(screen.getByText("Test provider unavailable")).toBeVisible();
  fireEvent.click(check);
  expect(screen.queryByText(/CONTRACT_CHANGE/)).toBeNull();
  fireEvent.click(screen.getByText("Show findings"));
  expect(screen.getByText(/CONTRACT_CHANGE/)).toBeVisible();
  expect(check).toBeChecked();
});

it("separates ready downloads from blocked desktop builds and both store submissions", async () => {
  f.run.mockResolvedValue({
    ...run,
    platforms: ["windows", "linux", "android", "ios"],
    tracks: [
      ...run.tracks,
      ...["ios", "windows", "android"].map((id) => ({
        id,
        state: "failed",
        name: id,
      })),
    ],
  });
  f.read.mockResolvedValue(review);
  f.request.mockResolvedValue({ key: "scoped" });
  f.start.mockRejectedValue(new Error("Not submitted"));
  openReview();
  expect(
    await screen.findByRole("link", { name: "Google Play setup" }),
  ).toHaveAttribute("href", "/?page=stores&app=demo&shop=play");
  expect(screen.getByRole("link", { name: "App Store setup" })).toHaveAttribute(
    "href",
    "/?page=stores&app=demo&shop=ios",
  );
  expect(screen.queryByText("Continue with exceptions")).toBeNull();
  fireEvent.click(screen.getByText("Review desktop downloads separately"));
  expect(screen.getByRole("checkbox", { name: /Windows/ })).toBeDisabled();
  fireEvent.click(screen.getByText("Review selected downloads"));
  expect(screen.getByText("Downloads · Linux")).toBeVisible();
  expect(screen.getByText("unit")).toBeVisible();
  fireEvent.click(screen.getByText("Continue with exceptions"));
  fireEvent.click(screen.getByRole("checkbox"));
  fireEvent.click(await screen.findByText("Publish anyway"));
  await screen.findByText("Not submitted");
  expect(f.request).toHaveBeenCalledWith("builds/run/review", {
    review: "ready",
    digest: "digest",
    accepted: true,
    platforms: ["linux"],
  });
  expect(f.start).toHaveBeenCalledWith(
    "profile",
    expect.objectContaining({ platforms: ["linux-x64"] }),
  );
});
