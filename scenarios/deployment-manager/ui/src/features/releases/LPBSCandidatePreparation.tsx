import { LatestCommit } from "../../nashira/LatestCommit";
import { Link } from "react-router-dom";
import { Retry, Waiting } from "../../nashira/feedback";
import { at, words } from "./releaseFormat";
import { Facts } from "./ReleaseFacts";
import { ReviewScope } from "./ReviewScope";
import { getErrorMessage } from "../../lib/utils";
import {
  useCandidatePreparation,
  terminalReceipt,
  type Preparation,
} from "./useCandidatePreparation";
import "./releaseDetail.css";

const structText = (fields: Record<string, unknown>, key: string) => {
  const field = fields[key];
  return typeof field === "string"
    ? field
    : field == null
      ? ""
      : JSON.stringify(field);
};

export function LPBSCandidatePreparation(props: Preparation) {
  const state = useCandidatePreparation(props);
  if (!state?.destination) return null;
  const packageInspection = state.context.data?.target?.format === "nsis";
  const {
    website,
    profileId,
    context,
    supportedTarget,
    currentProfile,
    capabilityDeclaration,
    destinationRevisionId,
    authorizationEpoch,
    sourceCommit,
    setSourceCommit,
    resetCandidate,
    setSourceDigest,
    setConfirmedDestination,
    sources,
    sourceDigest,
    exactSources,
    clean,
    buildSource,
    busy,
    ready,
    confirmedDestination,
    isCloudDestination,
    destination,
    prepare,
    built,
    result,
    qualification,
    receiptId,
    receiptQuery,
    receipt,
    reviewScope,
    prepareReadiness,
    review,
    setReview,
  } = state;
  function selectCommit(value: string) {
    resetCandidate();
    setSourceCommit(value);
    setSourceDigest("");
    setConfirmedDestination(false);
  }
  return (
    <section
      aria-label="Candidate preparation and journey evidence"
      className="rd-stack rd-build"
    >
      <h2>Build and check a signed candidate</h2>
      <p>
        {website
          ? "Enter the full 40-character commit to find the exact source. Signing and checking the installer will keep it private."
          : "Check a new installer against this release’s saved destination and signing profile."}
      </p>
      {context.isLoading && (
        <Waiting>Reading the profile, signing identity and policy…</Waiting>
      )}
      {context.error && (
        <Retry
          title="Build settings unavailable"
          error={context.error}
          retry={() => void context.refetch()}
        />
      )}
      {!currentProfile && context.data && (
        <p role="alert">
          The profile changed. Recheck the website before building.
        </p>
      )}
      {!supportedTarget && context.data && (
        <p role="alert">
          Choose a profile that matches the installer and signing identity for
          this release.
        </p>
      )}
      {!capabilityDeclaration && (
        <p role="alert">
          This release has no saved support or recovery owners to carry into a
          new build.
        </p>
      )}
      {(!destinationRevisionId || !authorizationEpoch) && (
        <p role="alert">The destination or its authorization is missing.</p>
      )}
      <details>
        <summary>Build settings</summary>
        <Facts
          copy
          values={{
            "Source commit": sourceCommit,
            "Current profile revision": context.data?.profile_revision,
            "Current readiness policy":
              context.data &&
              String(context.data.policy_version) +
                " · " +
                context.data.policy_digest,
            Installer:
              context.data?.target &&
              [context.data.target.id, context.data.target.format].join(" · "),
            "Required installations":
              context.data?.installation_scopes?.join(", "),
            "Signing identity": context.data?.signer_ref,
          }}
        />
      </details>
      <label>
        Candidate source commit
        <input
          disabled={busy}
          value={sourceCommit}
          {...(website
            ? { maxLength: 40, autoComplete: "off", pattern: "[0-9a-f]{40}" }
            : {})}
          onChange={(e) => selectCommit(e.target.value.trim())}
        />
      </label>
      {!busy && !sourceCommit && <LatestCommit select={selectCommit} />}
      {website && sourceCommit && !/^[a-f0-9]{40}$/.test(sourceCommit) && (
        <p role="status">Use a full, lowercase Git commit hash.</p>
      )}
      {sources.isLoading && (
        <Waiting>Looking for clean builds of this commit…</Waiting>
      )}
      {sources.error && (
        <Retry
          title="Source builds unavailable"
          error={sources.error}
          retry={() => void sources.refetch()}
        />
      )}
      {sources.data?.source_dirty && (
        <p role="alert">
          The source contains uncommitted changes. Check a clean revision to
          continue.
        </p>
      )}
      <label>
        Exact clean S2C release
        <select
          disabled={busy || !exactSources.length}
          value={sourceDigest}
          onChange={(e) => {
            resetCandidate();
            setSourceDigest(e.target.value);
            setConfirmedDestination(false);
          }}
        >
          <option value="">Select a source build</option>
          {exactSources.map((item) => (
            <option key={item.release_digest} value={item.release_digest}>
              {at(item.built_at)} · {item.release_digest}
            </option>
          ))}
        </select>
      </label>
      {clean && !exactSources.length && sourceCommit && (
        <div className="rd-stack">
          <p>No clean build found for this commit.</p>
          <button
            className="b"
            disabled={busy || !ready}
            onClick={() => buildSource.mutate()}
          >
            Build exact S2C source release
          </button>
        </div>
      )}
      {buildSource.isPending && (
        <Waiting>Building the pinned source release…</Waiting>
      )}
      {buildSource.error && (
        <p role="alert">{getErrorMessage(buildSource.error)}</p>
      )}
      <label className="rd-confirm">
        <input
          type="checkbox"
          disabled={busy}
          checked={confirmedDestination}
          onChange={(e) => {
            resetCandidate();
            setConfirmedDestination(e.target.checked);
          }}
        />
        <span>
          Use immutable {isCloudDestination ? "cloud" : "LPBS"} destination{" "}
          <code>{destinationRevisionId || "unavailable"}</code> on{" "}
          <strong>{destination.channel}</strong> with authorization epoch{" "}
          <code>{authorizationEpoch || "unavailable"}</code>.
        </span>
      </label>
      <button
        className="b pri"
        disabled={
          busy ||
          !ready ||
          !confirmedDestination ||
          !exactSources.some((item) => item.release_digest === sourceDigest)
        }
        onClick={() => {
          resetCandidate();
          prepare.mutate();
        }}
      >
        Build exact candidate
      </button>
      {prepare.isPending && (
        <Waiting>Building and registering the candidate…</Waiting>
      )}
      {prepare.error && <p role="alert">{getErrorMessage(prepare.error)}</p>}
      {built && (
        <section className="rd-stack" aria-label="Finalized candidate">
          <h3>Finalized candidate</h3>
          <Facts
            copy
            values={{
              Candidate: built.candidate_id,
              "Artifact manifest": built.artifact_manifest_digest,
              "Source release": sourceDigest,
              "Source commit": built.candidate.source_revision,
              "Profile revision": built.candidate.profile_revision,
              "Dependency lock": built.candidate.dependency_lock_digest,
              "Policy digest": built.candidate.policy_digest,
              "Build inputs": JSON.stringify(
                built.candidate.build_inputs ?? {},
              ),
              Intent: result?.candidate_intent?.candidate_intent_id,
            }}
          />
          {built.candidate.artifacts?.map((a) => (
            <Facts
              key={a.target.id}
              copy
              values={{
                [a.target.id]: a.digest,
                Signature: a.signature_digest,
                Signer: a.signer_ref,
              }}
            />
          ))}
          <button
            className="b"
            disabled={busy}
            onClick={() => qualification.mutate()}
          >
            {receiptId
              ? "Reattach Test Genie qualification"
              : packageInspection
                ? "Check Windows package"
                : "Run Test Genie customer journey qualification"}
          </button>
          {qualification.isPending && (
            <Waiting>Connecting to Test Genie…</Waiting>
          )}
          {qualification.error && (
            <p role="alert">{getErrorMessage(qualification.error)}</p>
          )}
          {receiptId && (
            <div
              aria-label="Test Genie qualification receipt"
              className="rd-stack"
            >
              <Facts copy values={{ "Test Genie receipt": receiptId }} />
              {receiptQuery.error ? (
                <Retry
                  title="Couldn’t read the qualification receipt"
                  error={receiptQuery.error}
                  retry={() => void receiptQuery.refetch()}
                />
              ) : (
                !terminalReceipt(receipt) && (
                  <Waiting>
                    {packageInspection
                      ? "Checking the Windows package…"
                      : "Checking the customer journey…"}
                  </Waiting>
                )
              )}
              {receipt && !receiptQuery.error && (
                <>
                  <p role="status">
                    {packageInspection
                      ? "Windows package inspection"
                      : "Journey qualification"}{" "}
                    · {words(receipt.state)} · revision {receipt.revision}
                  </p>
                  <p>{receipt.detail}</p>
                  {packageInspection && (
                    <p>
                      Installation, offline use and recovery require separate
                      Windows checks.
                    </p>
                  )}
                </>
              )}
            </div>
          )}
          <ReviewScope
            scope={reviewScope}
            onChange={() => setReview(null)}
            disabled={busy}
          />
          {!isCloudDestination &&
            terminalReceipt(receipt) &&
            !receiptQuery.error && (
              <button
                className="b pri"
                disabled={
                  busy ||
                  !ready ||
                  !reviewScope.complete ||
                  context.isFetching ||
                  receiptQuery.isFetching
                }
                onClick={() => prepareReadiness.mutate()}
              >
                Prepare readiness review from this candidate
              </button>
            )}
          {prepareReadiness.isPending && (
            <Waiting>Preparing readiness review…</Waiting>
          )}
          {isCloudDestination && (
            <p>
              The cloud update below uses this build and its Test Genie receipt.
            </p>
          )}
          {prepareReadiness.error && (
            <p role="alert">{getErrorMessage(prepareReadiness.error)}</p>
          )}
          {review && (
            <section
              aria-label="Prepared LPBS readiness review"
              className="rd-stack"
            >
              <h3>Readiness review · {words(review.status)}</h3>
              <Facts
                copy
                values={{
                  "Review key": review.reviewKey,
                  "Candidate ID": review.identity?.candidateId,
                  "Artifact digest": review.identity?.artifactDigest,
                }}
              />
              {review.findings.map((finding, index) => {
                const criterion =
                  structText(finding, "criterion_id") ||
                  structText(finding, "item_id") ||
                  "Finding " + String(index + 1);
                const status = structText(finding, "status");
                return (
                  <p
                    key={criterion}
                    className={status === "passed" ? "rd-good" : "rd-bad"}
                  >
                    {criterion} · {status} ·{" "}
                    {structText(finding, "message") ||
                      structText(finding, "detail")}
                  </p>
                );
              })}
              <p>Release approval remains a separate human decision.</p>
              {review.reviewKey && context.data?.scenario && (
                <Link
                  className="b pri"
                  to={{
                    pathname: "/",
                    search:
                      "?" +
                      new URLSearchParams({
                        page: "checks",
                        app: context.data.scenario,
                        profile: profileId,
                        review: review.reviewKey,
                      }).toString(),
                  }}
                >
                  Open this readiness review
                </Link>
              )}
            </section>
          )}
        </section>
      )}
    </section>
  );
}
