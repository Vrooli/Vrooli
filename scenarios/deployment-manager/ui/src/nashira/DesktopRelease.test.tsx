import { cleanup, fireEvent, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, expect, it, vi } from "vitest";
import { request } from "./shops";
import { operatorApi } from "../api/operator";
import {
  createCandidateIntent,
  getCandidatePreparationContext,
  listCloudCandidateReleases,
  startCandidateQualification,
  getCandidateQualification,
} from "../lib/api";
import { readinessApi } from "../api/readiness";
import { DesktopDestination } from "./DesktopDestination";

vi.mock("./shops", () => ({ request: vi.fn() }));
vi.mock("../api/operator", () => ({
  operatorApi: { releases: vi.fn(), lpbsConfig: vi.fn() },
}));
vi.mock("../lib/api", () => ({
  createCandidateIntent: vi.fn(),
  getCandidatePreparationContext: vi.fn(),
  listCloudCandidateReleases: vi.fn(),
  startCandidateQualification: vi.fn(),
  getCandidateQualification: vi.fn(),
}));
vi.mock("../api/readiness", () => ({
  readinessApi: {
    getReviewScope: vi.fn(),
    prepareReview: vi.fn(),
    approveReview: vi.fn(),
  },
}));
vi.mock("./CloudOwner", () => ({
  OwnerLink: ({ label, path }: { label: string; path: string }) => (
    <a href={path}>{label}</a>
  ),
}));

const profile = "lpbs/linux",
  app = "landing-page-business-suite",
  commit = "a".repeat(40),
  digest = "b".repeat(64);
const cfg = {
  profile_id: profile,
  lpbs_domain: "https://example.test",
  lpbs_remote_profile: "website",
  lpbs_app_key: app,
  default_channel: "stable",
  update_url: "",
};
const ctx = {
  profile_id: profile,
  scenario: app,
  profile_version: 4,
  profile_revision: "version-4",
  policy_version: 3,
  policy_digest: "sha256:policy",
  linux_signer_ref: "gpg:managed",
};
const website = {
  app,
  profile,
  profile_version: 4,
  app_key: app,
  domain: cfg.lpbs_domain,
  update_url: "",
  destination: {
    destination_revision_id: "site-0",
    revision: {
      kind: "lpbs",
      destination_id: "website",
      channel: "stable",
      configuration_digest: "sha256:" + digest,
      expected_channel_revision: "0",
    },
  },
};
afterEach(() => {
  cleanup();
  sessionStorage.clear();
  vi.resetAllMocks();
});
function show(releases: ({ id: string } & Record<string, unknown>)[] = []) {
  vi.mocked(operatorApi.lpbsConfig).mockResolvedValue(cfg);
  vi.mocked(operatorApi.releases).mockResolvedValue({ releases });
  renderWithProviders(
    <MemoryRouter
      basename="/proxy/dm"
      initialEntries={["/proxy/dm/?page=street&shop=website"]}
    >
      <DesktopDestination
        app={app}
        profile={profile}
        candidate={{ format: "appimage" }}
      />
    </MemoryRouter>,
    { withoutRouter: true },
  );
  fireEvent.click(screen.getByText("Website for releases"));
}
async function submitTeam() {
  fireEvent.change(await screen.findByLabelText("Responsible team"), {
    target: { value: "Operations" },
  });
  fireEvent.change(screen.getByLabelText("Customer support contact"), {
    target: { value: "support@example.test" },
  });
  fireEvent.click(
    screen.getByRole("button", { name: "Confirm website and continue" }),
  );
}
it("supports an empty history, signing setup and exact review return under a proxy", async () => {
  vi.mocked(getCandidatePreparationContext)
    .mockRejectedValueOnce(
      new Error(
        "[failed_precondition] profile has no current enabled Linux signing identity",
      ),
    )
    .mockResolvedValue(ctx);
  vi.mocked(request).mockResolvedValue(website);
  vi.mocked(listCloudCandidateReleases).mockResolvedValue({
    source_commit: commit,
    source_dirty: false,
    candidates: [
      {
        scenario_id: app,
        source_snapshot: "pinned-git-commit",
        release_digest: digest,
        source_commit: commit,
        complete: true,
        built_at: "2026-01-01T00:00:00Z",
        bundle_sha256: "c".repeat(64),
        goos: "linux",
        goarch: "amd64",
      },
    ],
  });
  vi.mocked(createCandidateIntent).mockResolvedValue({
    candidate_intent: {
      candidate_intent_id: "intent",
      created_at: "2026-01-01T00:00:00Z",
    },
    candidate: {
      candidate_id: "candidate",
      artifact_manifest_digest: "manifest",
      created_at: "2026-01-01T00:00:00Z",
      candidate: {
        source_revision: commit,
        profile_revision: ctx.profile_revision,
        dependency_lock_digest: "sha256:lock",
        policy_digest: ctx.policy_digest,
        artifacts: [],
      },
    },
  });
  vi.mocked(startCandidateQualification).mockResolvedValue({
    candidate_id: "candidate",
    candidate_intent_id: "intent",
    receipt: {
      receipt_id: "receipt",
      state: "RECEIPT_STATE_QUEUED",
      revision: 1,
    },
  });
  vi.mocked(getCandidateQualification).mockResolvedValue({
    receipt: {
      receipt_id: "receipt",
      state: "RECEIPT_STATE_SUCCEEDED",
      revision: 4,
    },
  });
  vi.mocked(readinessApi.getReviewScope).mockResolvedValue({
    facts: {
      declared_features: "true",
      declared_meters: "true",
      declared_enforcement: "true",
      packaged_platform: "true",
      persistent_storage: "true",
    },
    declarations: {},
  } as never);
  vi.mocked(readinessApi.prepareReview).mockResolvedValue({
    reviewKey: "review/1",
    status: "agent_review",
    identity: { candidateId: "candidate", artifactDigest: "manifest" },
    findings: [],
  } as never);
  show();
  fireEvent.click(
    await screen.findByRole("button", { name: "Prepare a signed release" }),
  );
  expect(
    await screen.findByRole("link", { name: "Set up Linux signing" }),
  ).toHaveAttribute(
    "href",
    "/?view=signing&scenario=landing-page-business-suite",
  );
  expect(request).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button", { name: "Check signing again" }));
  await submitTeam();
  await screen.findByText(/no prior version/);
  expect(request).toHaveBeenCalledWith("shops/website/destination", {
    app,
    profile,
    profile_version: 4,
  });
  // The build form is split out of the initial desktop page.
  const source = await screen.findByLabelText(
    "Candidate source commit",
    {},
    {
      timeout: 4000,
    },
  );
  fireEvent.change(source, { target: { value: commit } });
  fireEvent.change(await screen.findByLabelText("Exact clean S2C release"), {
    target: { value: digest },
  });
  fireEvent.click(screen.getByLabelText(/Use immutable LPBS destination/));
  fireEvent.click(
    screen.getByRole("button", { name: "Build exact candidate" }),
  );
  fireEvent.click(
    await screen.findByRole("button", {
      name: "Run Test Genie customer journey qualification",
    }),
  );
  expect(createCandidateIntent).toHaveBeenCalledWith(
    expect.objectContaining({
      profileId: profile,
      destinationRevisionId: "site-0",
      authorizationEpoch: 4n,
      candidateCommit: commit,
      sourceReleaseDigest: digest,
      expectedLinuxSignerRef: ctx.linux_signer_ref,
      capabilityDeclaration: expect.objectContaining({
        support_owner: "Operations",
      }) as unknown,
    }),
  );
  fireEvent.change(await screen.findByLabelText("Audience"), {
    target: { value: "storefront" },
  });
  fireEvent.change(screen.getByLabelText("Payment model"), {
    target: { value: "subscription" },
  });
  fireEvent.click(
    screen.getByRole("button", {
      name: "Prepare readiness review from this candidate",
    }),
  );
  expect(
    await screen.findByRole("link", { name: "Open this readiness review" }),
  ).toHaveAttribute(
    "href",
    "/proxy/dm?page=checks&app=landing-page-business-suite&profile=lpbs%2Flinux&review=review%2F1",
  );
  expect(readinessApi.approveReview).not.toHaveBeenCalled();
});
it("keeps update links under the router and rejects a changed website", async () => {
  vi.mocked(getCandidatePreparationContext).mockResolvedValue(ctx);
  vi.mocked(request).mockResolvedValue({
    ...website,
    domain: "https://other.test",
  });
  show([
    {
      id: "old/1",
      release_version: "1.2",
      profile_id: profile,
      status: "published",
      channel: "stable",
      destination_revision: website.destination.revision,
    },
  ]);
  expect(
    await screen.findByRole("link", { name: "Prepare an update from 1.2" }),
  ).toHaveAttribute("href", "/proxy/dm/releases/old%2F1?prepare=1");
  fireEvent.click(
    screen.getByRole("button", { name: "Prepare a signed release" }),
  );
  await submitTeam();
  expect(await screen.findByRole("alert")).toHaveTextContent("website changed");
  expect(createCandidateIntent).not.toHaveBeenCalled();
});

it.each([
  ["web-console", "Web Console supports signed cloud staging only."],
  ["system-monitor", "System Monitor needs a signed Electron project."],
])(
  "offers private testing without misleading signing setup for %s",
  (app, blocker) => {
    renderWithProviders(
      <DesktopDestination app={app} profile="first" candidate={{ blocker }} />,
    );
    expect(screen.getByText("Private Linux builds only.")).toBeVisible();
    expect(screen.getByText(blocker)).toBeVisible();
    expect(screen.queryByText("Website for releases")).toBeNull();
    expect(screen.queryByText("Set up Linux signing")).toBeNull();
    expect(operatorApi.lpbsConfig).not.toHaveBeenCalled();
    expect(getCandidatePreparationContext).not.toHaveBeenCalled();
  },
);
it("keeps connectivity errors distinct from signing setup", async () => {
  vi.mocked(getCandidatePreparationContext).mockRejectedValueOnce(
    new Error("network unreachable"),
  );
  show();
  fireEvent.click(
    await screen.findByRole("button", { name: "Prepare a signed release" }),
  );
  expect(await screen.findByRole("alert")).toHaveTextContent(
    "access and connection",
  );
  expect(
    screen.queryByRole("link", { name: "Set up Linux signing" }),
  ).toBeNull();
  expect(request).not.toHaveBeenCalled();
});
