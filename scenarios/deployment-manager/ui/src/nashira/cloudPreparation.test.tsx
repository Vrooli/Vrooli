import { afterEach, it, expect, vi } from "vitest";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { cleanup, screen, fireEvent, waitFor } from "@testing-library/react";
import { LatestCommit } from "./LatestCommit";
import { request } from "./shops";
import {
  prepareCloudBuild,
  preparationKey,
  readDraft,
  writeDraft,
  type Draft,
} from "./cloudPreparation";
import {
  buildCloudCandidateRelease,
  createCandidateIntent,
  getCandidateIntent,
  startCandidateQualification,
  reserveCandidateIntent,
} from "../lib/api";

vi.mock("./shops", () => ({ request: vi.fn() }));
vi.mock("../api/operator", () => ({
  operatorApi: { prepareCloudDestination: vi.fn() },
}));
vi.mock("../lib/api", () => ({
  getCandidateIntent: vi.fn(),
  reserveCandidateIntent: vi.fn(),
  createCandidateIntent: vi.fn(),
  buildCloudCandidateRelease: vi.fn(),
  startCandidateQualification: vi.fn(),
}));
const commit = "a".repeat(40);
const profile = {
  id: "web-console/staging",
  scenario: "web-console",
  name: "Aquila",
  tiers: [4],
  version: 2,
};
const ctx = {
  scenario: profile.scenario,
  profile_id: profile.id,
  profile_version: 2,
  profile_revision: "p2",
  linux_signer_ref: "linux",
  policy_digest: "policy",
  policy_version: 4,
};
const draft = {
  commit,
  region: "nbg1",
  version: "2.0.1",
  revision: "target",
  digest: "b".repeat(64),
};
const record = {
  candidate_intent_id: "intent",
  created_at: "2026-12-26",
  intent: {
    scenario: profile.scenario,
    profile_id: profile.id,
    candidate_commit: commit,
    profile_revision: "p2",
    expected_linux_signer_ref: "linux",
    policy_digest: "policy",
    policy_version: 4,
    targets: [
      {
        platform: "linux",
        id: "linux-x64",
        os: "linux",
        architecture: "x64",
        format: "tar.gz",
      },
    ],
    channel: "staging",
    authorization_epoch: "2",
    destination_revision_id: "target",
    source_release_digest: draft.digest,
    capability_declaration: {
      customer_contact: "support@example.invalid",
      incident_owner: "team",
      support_owner: "team",
      release_authority: "team",
      rollback_authority: "team",
      degraded_mode_authority: "team",
    },
  },
};
const options = {
  profile,
  environment: "staging",
  ctx,
  draft,
  contact: "support@example.invalid",
  team: "team",
  phase: vi.fn(),
  save: (d: Draft) => writeDraft(key, d),
};
const key = preparationKey(options);
afterEach(() => {
  writeDraft(key, null);
  cleanup();
  vi.resetAllMocks();
});

it("resumes a lost signing reply without rebuilding, signing twice or storing the team's contact", async () => {
  vi.mocked(reserveCandidateIntent).mockResolvedValue({
    candidate_intent: record,
  });
  vi.mocked(createCandidateIntent).mockRejectedValue(
    new Error("reply dropped"),
  );
  await expect(prepareCloudBuild(options)).rejects.toThrow("reply dropped");
  const saved = readDraft(key);
  if (!saved) throw new Error("Missing saved preparation");
  expect(saved.intent).toBe("intent");
  expect(sessionStorage.getItem(key)).not.toContain(options.contact);
  expect(
    readDraft(
      preparationKey({ ...options, profile: { ...profile, version: 3 } }),
    ),
  ).toBeNull();
  vi.mocked(getCandidateIntent).mockResolvedValue({
    candidate_intent: record,
    candidate: {
      candidate_id: "candidate",
      candidate: { source_revision: commit },
      artifact_manifest_digest: "digest",
      created_at: "2026-12-26",
    },
  } as Awaited<ReturnType<typeof getCandidateIntent>>);
  vi.mocked(startCandidateQualification).mockResolvedValue({
    candidate_id: "candidate",
    candidate_intent_id: "intent",
    receipt: { receipt_id: "receipt", revision: 1, state: "pending" },
  });
  const result = await prepareCloudBuild({ ...options, draft: saved });
  expect(result.link.receipt_id).toBe("receipt");
  const qualified = readDraft(key);
  if (!qualified) throw new Error("Missing saved receipt");
  await prepareCloudBuild({ ...options, draft: qualified });
  expect(buildCloudCandidateRelease).not.toHaveBeenCalled();
  expect(reserveCandidateIntent).toHaveBeenCalledTimes(1);
  expect(createCandidateIntent).toHaveBeenCalledTimes(1);
  expect(startCandidateQualification).toHaveBeenCalledTimes(1);
});
it.each([
  "scenario",
  "profile_id",
  "candidate_commit",
  "destination_revision_id",
  "source_release_digest",
  "policy_digest",
  "expected_linux_signer_ref",
])("rejects mismatched saved %s before signing", async (field) => {
  vi.mocked(getCandidateIntent).mockResolvedValue({
    candidate_intent: {
      ...record,
      intent: { ...record.intent, [field]: "different" },
    },
  });
  await expect(
    prepareCloudBuild({ ...options, draft: { ...draft, intent: "intent" } }),
  ).rejects.toThrow(/no longer matches/);
  expect(createCandidateIntent).not.toHaveBeenCalled();
  expect(startCandidateQualification).not.toHaveBeenCalled();
});
it("pins the latest commit on explicit request and preserves manual entry on failure", async () => {
  const select = vi.fn();
  vi.mocked(request)
    .mockResolvedValueOnce({ commit: "HEAD" })
    .mockResolvedValueOnce({ commit });
  renderWithProviders(<LatestCommit select={select} />);
  expect(request).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button"));
  expect(await screen.findByRole("alert")).toHaveTextContent(/Paste/);
  expect(select).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole("button"));
  await waitFor(() => expect(select.mock.calls[0]?.[0]).toBe(commit));
});
