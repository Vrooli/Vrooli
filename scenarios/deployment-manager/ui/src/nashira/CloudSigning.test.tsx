import { cleanup, fireEvent, screen } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { useLocation } from "react-router-dom";
import { afterEach, expect, it, vi } from "vitest";
import { CloudPrepare } from "./CloudPrepare";
import { preparationKey, readDraft } from "./cloudPreparation";
import type { Release } from "../lib/api";

vi.mock("../features/releases/ExistingCloudUpdateReview", () => ({
  ExistingCloudUpdateReview: ({
    release,
    acquireRegion,
  }: {
    release: Partial<Release>;
    acquireRegion: string;
  }) => (
    <div data-testid="review">
      {[
        release.profile_id,
        release.destination_revision_id,
        release.channel,
        release.destination_revision?.destination_id,
        acquireRegion,
      ].join("|")}
    </div>
  ),
}));
const props = {
  profile: {
    scenario: "web-console",
    id: "web-console/staging",
    name: "Web Console staging",
    version: 3,
    tiers: [4],
  },
  environment: "staging",
};
const source = "a".repeat(40);
const releaseDigest = "b".repeat(64);
const revision = "signed-destination";
const context = {
  profileId: props.profile.id,
  profileVersion: 3,
  scenario: props.profile.scenario,
  profileRevision: "profile-v3",
  policyVersion: 5,
  policyDigest: "policy",
  linuxSignerRef: "gpg:" + "f".repeat(40),
};
const procedures: string[] = [];
function owner() {
  let intent: unknown;
  let reads = 0;
  const destination = {
    destinationRevisionId: revision,
    destinationId: "staging.vrooli.com/fsn1",
    channel: "staging",
    kind: "cloud-provision",
  };
  vi.stubGlobal("fetch", async (url: string, init: RequestInit) => {
    const method = url.split("/").pop() ?? "";
    procedures.push(method);
    const body: unknown = await new Response(init.body).json();
    switch (method) {
      case "GetCandidatePreparationContext":
        if (!reads++)
          return Response.json({ code: "unavailable", message: "Busy" }, { status: 503 });
        return Response.json({ context });
      case "PrepareCloudDestination":
        if (
          !body ||
          typeof body !== "object" ||
          !("acquireRegion" in body) ||
          body.acquireRegion !== "fsn1"
        )
          throw new Error("Wrong staging region");
        return Response.json({
          destination: { destinationRevisionId: revision, revision: destination },
        });
      case "build":
        return Response.json({
          candidate: {
            source_commit: source,
            scenario_id: props.profile.scenario,
            complete: true,
            goos: "linux",
            goarch: "amd64",
            release_digest: releaseDigest,
            bundle_sha256: "e".repeat(64),
          },
        });
      case "ReserveCandidateIntent":
        if (!body || typeof body !== "object" || !("intent" in body))
          throw new Error("Missing intent");
        intent = body.intent;
        return Response.json({
          candidateIntent: { candidateIntentId: "reserved", intent },
        });
      case "CreateCandidateIntent":
        return Response.json(
          { code: "deadline_exceeded", message: "Lost response" },
          { status: 504 },
        );
      case "GetCandidateIntent":
        return Response.json({
          candidateIntent: { candidateIntentId: "reserved", intent },
          candidate: {
            candidateId: "signed",
            artifactManifestDigest: "manifest",
            candidate: { sourceRevision: source },
          },
        });
      case "StartCandidateQualification":
        return Response.json({
          candidateId: "signed",
          candidateIntentId: "reserved",
          receipt: { receiptId: "check-7" },
        });
      default:
        throw new Error("Unexpected request " + method);
    }
  });
  return () => intent;
}
function Route() {
  return <output data-testid="url">{useLocation().search}</output>;
}
function mount(query = "") {
  return renderWithProviders(
    <>
      <CloudPrepare {...props} />
      <Route />
    </>,
    { route: "/?page=cloud" + query },
  );
}
afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
  sessionStorage.removeItem(preparationKey(props));
  procedures.length = 0;
});

it("resumes a lost signing response using the reserved intent and never orders a server during preparation", async () => {
  const issued = owner();
  const first = mount();
  fireEvent.click(screen.getByText("Prepare staging"));
  fireEvent.click(await screen.findByText("Try again"));
  const submit = await screen.findByRole("button", { name: "Sign and run checks" });
  const set = (name: RegExp, value: string) =>
    fireEvent.change(screen.getByLabelText(name), { target: { value } });
  set(/Staging server/, "fsn1");
  set(/Source commit/, " " + source.toUpperCase() + " ");
  set(/Release version/, "2.0.0");
  set(/Responsible team/, "Reliability");
  expect(submit).toBeDisabled();
  set(/Customer support contact/, "team@example.invalid");
  expect(submit).toBeEnabled();
  fireEvent.click(submit);
  await screen.findByText(/signing service or check runner/);
  expect(issued()).toMatchObject({
    profileId: props.profile.id,
    candidateCommit: source,
    destinationRevisionId: revision,
    sourceReleaseDigest: releaseDigest,
    authorizationEpoch: "3",
    targets: [{ format: "tar.gz" }],
    capabilityDeclaration: {
      supportOwner: "Reliability",
      customerContact: "team@example.invalid",
    },
  });
  const key = preparationKey(props);
  expect(readDraft(key)).toMatchObject({
    commit: source,
    region: "fsn1",
    revision,
    digest: releaseDigest,
    intent: "reserved",
  });
  expect(sessionStorage.getItem(key)).not.toMatch(/Reliability|team@example/);
  first.unmount();
  const second = mount();
  fireEvent.click(await screen.findByText("Resume preparation"));
  expect(await screen.findByTestId("review")).toHaveTextContent(
    "web-console/staging|signed-destination|staging|staging.vrooli.com/fsn1|fsn1",
  );
  expect(
    Object.fromEntries(new URLSearchParams(screen.getByTestId("url").textContent ?? "")),
  ).toMatchObject({
    cloud_candidate_id: "signed",
    cloud_candidate_intent_id: "reserved",
    cloud_qualification_receipt_id: "check-7",
    cloud_artifact_manifest_digest: "manifest",
    cloud_version: "2.0.0",
    region: "fsn1",
  });
  expect(procedures).toEqual([
    "GetCandidatePreparationContext",
    "GetCandidatePreparationContext",
    "PrepareCloudDestination",
    "build",
    "ReserveCandidateIntent",
    "CreateCandidateIntent",
    "GetCandidatePreparationContext",
    "GetCandidateIntent",
    "StartCandidateQualification",
  ]);
  second.unmount();
  mount();
  fireEvent.click(await screen.findByText("Open saved review"));
  await screen.findByTestId("review");
  expect(procedures.slice(9)).toEqual([
    "GetCandidatePreparationContext",
    "GetCandidateIntent",
  ]);
  fireEvent.click(screen.getByText("Change build"));
  expect(readDraft(key)).toBeNull();
  expect(screen.getByTestId("url").textContent).not.toContain("cloud_candidate");
  expect(screen.getByLabelText("Source commit")).toHaveValue(source);
});
it("rejects a saved review naming an unsupported staging region before loading build controls", async () => {
  owner();
  mount(
    "&cloud_candidate_id=signed&cloud_candidate_intent_id=reserved&cloud_artifact_manifest_digest=manifest&cloud_qualification_receipt_id=checks&cloud_revision=rev&cloud_version=1&region=unknown",
  );
  expect(screen.getByRole("alert")).toHaveTextContent(
    "no longer matches the selected server",
  );
  expect(screen.queryByTestId("review")).toBeNull();
  fireEvent.click(screen.getByText("Change build"));
  expect(screen.getByText("Prepare staging")).toBeEnabled();
  expect(procedures).not.toContain("CreateCandidateIntent");
});
