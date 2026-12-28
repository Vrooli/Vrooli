import { it, vi, expect, afterEach } from "vitest";
import * as api from "./api";
import { readinessApi } from "../api/readiness";
afterEach(() => vi.unstubAllGlobals());
it("requests an owner observation by operation ID and requires the sample time", async () => {
  const sample = {
    operationId: "op/1",
    releaseId: "r",
    profileId: "p",
    deploymentId: "dep",
    expectedReleaseDigest: "bundle",
    observedAt: "2026-09-08T12:14:52.000Z",
  };
  const f = vi.fn(async (_url: string, _init: RequestInit) => Response.json(sample));
  vi.stubGlobal("fetch", f);
  expect(await api.observeCloudHealth("op/1")).toMatchObject(sample);
  const call = f.mock.calls[0];
  expect(call?.[0]).toMatch(/ReleasesService\/ObserveCloudHealth$/);
  expect(JSON.parse(new TextDecoder().decode(call?.[1].body as Uint8Array))).toEqual({
    operationId: "op/1",
  });
  f.mockResolvedValueOnce(Response.json({ ...sample, observedAt: undefined }));
  await expect(api.observeCloudHealth("op/1")).rejects.toThrow("dated observation");
});
it("binds candidate builds to the selected commit and validates missing responses", async () => {
  const fetcher = vi
    .fn<(url: string, init: { body?: string }) => Promise<Response>>()
    .mockResolvedValueOnce(Response.json({}))
    .mockResolvedValueOnce(Response.json({ candidate: { id: "demo" } }))
    .mockResolvedValueOnce(
      Response.json({ error: "Unavailable" }, { status: 409 }),
    )
    .mockResolvedValueOnce(Response.json({}));
  vi.stubGlobal("fetch", fetcher);
  await api.listCloudCandidateReleases("a+b");
  expect(fetcher.mock.calls[0]?.[0]).toContain("source_commit=a%2Bb");
  const build = () =>
    api.buildCloudCandidateRelease("a+b", "demo", "linux", "amd64");
  expect(await build()).toEqual({ id: "demo" });
  expect(JSON.parse(fetcher.mock.calls[1]?.[1].body ?? "")).toMatchObject({
    source_commit: "a+b",
    scenario_id: "demo",
  });
  await expect(build()).rejects.toThrow("Unavailable");
  await expect(build()).rejects.toThrow("did not return");
});
it("keeps recovery requests on the specified operation and uses POST", async () => {
  const f = vi.fn(async (_url: string, _init: RequestInit) =>
    Response.json({}),
  );
  vi.stubGlobal("fetch", f);
  await api.listCloudDeployments("a+b");
  await api.getReleaseOperation("op/1");
  await api.resumeCloudVerification("op/1");
  await api.reconcileCloudRecovery("op/1");
  await api.prepareLeaseRenewalReview("op/1");
  expect(
    f.mock.calls.map(([url, init]) => [url.split("/api/v1/")[1], init.method]),
  ).toEqual([
    ["cloud/deployments?scenario_id=a%2Bb", "GET"],
    ["release-operations/op%2F1", "GET"],
    ...[
      "resume-cloud-verification",
      "reconcile-cloud-recovery",
      "request-cloud-lease-renewal",
    ].map((end) => ["release-operations/op%2F1/" + end, "POST"]),
  ]);
});
it("carries intent, review and receipt identities across Connect calls", async () => {
  const f = vi.fn(async (_url: string, _init: RequestInit) =>
    Response.json({}),
  );
  vi.stubGlobal("fetch", f);
  await api.createCandidateIntent({
    scenario: "x",
    profileId: "p",
    candidateCommit: "c",
    profileRevision: "r",
    expectedLinuxSignerRef: "ref",
    policyDigest: "digest",
    targets: [],
    channel: "stable",
    policyVersion: 1,
    destinationRevisionId: "dest",
    authorizationEpoch: 2n,
    sourceReleaseDigest: "sha",
  });
  await api.getCandidateIntent("intent");
  await api.startCandidateQualification("candidate", "intent");
  await api.getCandidateQualification("receipt");
  await api.getReleaseDossier("release");

  await readinessApi.prepareReview({});
  await readinessApi.getReview("review");
  await readinessApi.approveReview({});
  await expect(api.getCandidatePreparationContext("p")).rejects.toThrow(
    "missing",
  );
  f.mockResolvedValueOnce(
    Response.json({ context: { profileId: "p", profileRevision: "r" } }),
  );
  expect(await api.getCandidatePreparationContext("p")).toMatchObject({
    profile_id: "p",
    profile_revision: "r",
  });
  const bodies = f.mock.calls.map(
    ([, init]) =>
      JSON.parse(new TextDecoder().decode(init.body as Uint8Array)) as Record<
        string,
        unknown
      >,
  );
  expect(bodies[0]?.intent).toMatchObject({
    profileId: "p",
    authorizationEpoch: "2",
  });
  expect(bodies.slice(1, 5)).toEqual([
    { candidateIntentId: "intent" },
    { candidateId: "candidate", candidateIntentId: "intent" },
    { receiptId: "receipt" },
    { releaseId: "release" },

  ]);
  expect(bodies[6]).toEqual({ reviewKey: "review" });
});
