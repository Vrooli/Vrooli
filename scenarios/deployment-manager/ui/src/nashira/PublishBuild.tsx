import {
  reviewedDownloads,
  downloadNames,
  matchTarget,
  canPrepare,
} from "./releaseTargets";
import { PlatformSetup } from "./ReleaseDestinations";
import { useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { useMutation, useQuery } from "@tanstack/react-query";
import { CheckCircle2, Package } from "lucide-react";
import type { ReviewResponse } from "@vrooli/proto-types/deployment-manager/v1/readiness/readiness_pb";
import { readinessApi } from "../api/readiness";
import {
  listProfiles,
  getProfileLPBSConfig,
  getRelease,
  getReleaseOperation,
  startRelease,
} from "../lib/api";
import { Folio } from "./Folio";
import { DesktopDestination } from "./DesktopDestination";
import { destination } from "./destinations";
import { usePreset } from "./usePreset";
import { request, readShops } from "./shops";
import type { Build } from "./builds";

function matches(build: Build, profile: string, review: ReviewResponse) {
  const id = review.identity;
  return !!(
    review.reviewKey &&
    id &&
    id.profileId === profile &&
    id.scenario === build.scenario &&
    id.candidateCommit === build.commit &&
    id.candidateId &&
    id.artifactDigest &&
    id.destinationRevisionId &&
    id.authorizationEpoch > 0n &&
    Number.isSafeInteger(Number(id.authorizationEpoch)) &&
    id.channel &&
    id.targets.length === build.platforms.length &&
    build.platforms.every((p) =>
      id.targets.some((t) => matchTarget(build, p, t)),
    )
  );
}

export function PublishBuild({
  run,
  accepted,
  disabled,
}: {
  run: Build;
  accepted: boolean;
  disabled: boolean;
}) {
  const [selected, select] = useState("");
  const preset = usePreset(run.scenario, run.scenario);
  const profiles = useQuery({
    queryKey: ["profiles"],
    queryFn: () => listProfiles(),
    retry: false,
  });
  const available =
    profiles.data?.filter(
      (p) => p.scenario === run.scenario && destination(p) === "desktop",
    ) ?? [];
  const profile =
    available.find((p) => p.id === selected)?.id ||
    (available.length === 1 ? available[0]?.id : "");
  if (profiles.error)
    return (
      <button className="b" onClick={() => void profiles.refetch()}>
        Retry loading profiles
      </button>
    );
  if (!profiles.data) return <p role="status">Checking release profiles…</p>;
  if (!available.length && !canPrepare(run)) return <PlatformSetup run={run} />;
  if (!available.length)
    return (
      <>
        <p>Connect a website to distribute signed downloads.</p>
        <button
          className="b pri"
          disabled={preset.isPending}
          onClick={() => preset.mutate("desktop")}
        >
          Create desktop profile
        </button>
        {preset.error && <p role="alert">{preset.error.message}</p>}
      </>
    );
  return (
    <>
      {available.length > 1 && (
        <label>
          Release profile
          <select value={profile} onChange={(e) => select(e.target.value)}>
            <option value="">Choose a profile</option>
            {available.map((p) => (
              <option key={p.id} value={p.id}>
                {p.name}
              </option>
            ))}
          </select>
        </label>
      )}
      {profile && (
        <Candidate
          key={profile}
          profile={profile}
          run={run}
          accepted={accepted}
          disabled={disabled}
        />
      )}
    </>
  );
}

function Candidate({
  profile,
  run,
  accepted,
  disabled,
}: {
  profile: string;
  run: Build;
  accepted: boolean;
  disabled: boolean;
}) {
  const [, go] = useSearchParams();
  const [chosen, choose] = useState("");
  const query = useQuery({
    queryKey: ["build-release", profile, run.id, run.platforms],
    retry: false,
    queryFn: async ({ signal }) => {
      const candidates: ReviewResponse[] = [];
      const seen = new Set<string>();
      let token = "";
      do {
        if (seen.has(token))
          throw new Error("The review service repeated a page.");
        seen.add(token);
        const page = await readinessApi.listReviews(
          run.scenario,
          profile,
          token,
          signal,
        );
        candidates.push(
          ...page.reviews.filter(
            (r) =>
              matches(run, profile, r) &&
              !["superseded", "promoted"].includes(r.status),
          ),
        );
        token = page.nextPageToken;
      } while (token);
      return { candidates };
    },
  });
  const candidates = query.data?.candidates ?? [];
  const review =
    candidates.find((r) => r.reviewKey === chosen) ||
    (candidates.length === 1 ? candidates[0] : undefined);
  const setup = useQuery({
    queryKey: ["candidate-setup", run.scenario, profile],
    queryFn: () => readShops(run.scenario, profile),
    enabled: !!query.data && !candidates.length && canPrepare(run),
    retry: false,
  });
  const site = useQuery({
    queryKey: ["desktop-website", profile],
    queryFn: () => getProfileLPBSConfig(profile),
    enabled: !!review,
    retry: false,
  });
  const publish = useMutation({
    retry: false,
    mutationFn: async () => {
      if (!review || disabled)
        throw new Error("Review these checks before publishing.");
      const fresh = await readinessApi.getReview(review.reviewKey);
      const id = fresh.identity;
      if (
        !id ||
        fresh.reviewKey !== review.reviewKey ||
        fresh.status !== "approved" ||
        !matches(run, profile, fresh) ||
        id.candidateId !== review.identity?.candidateId ||
        id.artifactDigest !== review.identity?.artifactDigest ||
        id.authorizationEpoch !== review.identity?.authorizationEpoch ||
        id.channel !== review.identity?.channel ||
        id.targets.join() !== review.identity?.targets.join() ||
        id.destinationRevisionId !== review.identity?.destinationRevisionId
      )
        throw new Error("The approved candidate changed. Refresh this review.");
      const decision = await request<{ key: string }>(
        "builds/" + encodeURIComponent(run.id) + "/review",
        {
          review: review.reviewKey,
          digest: run.digest,
          accepted,
          platforms: run.platforms,
        },
      );
      if (!decision?.key)
        throw new Error("Couldn’t confirm the release decision.");
      const started = await startRelease(profile, {
        git_commit_hash: id.candidateCommit,
        release_version: run.version,
        channel: id.channel,
        platforms: id.targets,
        candidate_id: id.candidateId,
        destination_revision_id: id.destinationRevisionId,
        artifact_digest: id.artifactDigest,
        authorization_epoch: Number(id.authorizationEpoch),
        readiness_review_key: review.reviewKey,
        idempotency_key: decision.key,
      });
      if (!started.operation_id)
        throw new Error(
          "No operation receipt. Check release history before retrying.",
        );
      return started.operation_id;
    },
    onSuccess: (operation_id) =>
      go({ page: "review", id: run.id, operation_id }),
  });
  if (query.error)
    return (
      <button className="b" onClick={() => void query.refetch()}>
        Retry release checks
      </button>
    );
  if (!query.data) return <p role="status">Checking signed candidates…</p>;
  return (
    <>
      {candidates.length > 1 && (
        <label>
          Signed candidate
          <select value={chosen} onChange={(e) => choose(e.target.value)}>
            <option value="">Choose a candidate</option>
            {candidates.map((c) => (
              <option key={c.reviewKey} value={c.reviewKey}>
                {c.identity?.candidateId} · {c.status}
              </option>
            ))}
          </select>
        </label>
      )}
      {review ? (
        <>
          <div className="drow">
            <Package />
            <div>
              <strong>
                {site.data?.lpbs_domain || "Website"} ·{" "}
                {review.identity?.channel}
              </strong>
              <small>
                {review.identity?.targets.join(", ")} ·{" "}
                {run.commit.slice(0, 10)}
              </small>
            </div>
          </div>
          <Link
            className="b"
            to={
              "?" +
              new URLSearchParams({
                page: "checks",
                app: run.scenario,
                profile,
                review: review.reviewKey,
              }).toString()
            }
          >
            View signed candidate · {review.status}
          </Link>
          {site.error && (
            <button className="b" onClick={() => void site.refetch()}>
              Retry website lookup
            </button>
          )}
          {review.status === "approved" && (
            <div className="dbtn">
              <button
                className="b pri"
                disabled={
                  disabled ||
                  publish.isPending ||
                  site.isError ||
                  !site.data?.lpbs_domain ||
                  site.data.profile_id !== profile
                }
                onClick={() => publish.mutate()}
              >
                {publish.isPending
                  ? "Starting publication…"
                  : accepted || disabled
                    ? "Publish anyway"
                    : "Publish update"}
              </button>
            </div>
          )}
          {publish.error && <p role="alert">{publish.error.message}</p>}
        </>
      ) : !candidates.length && !canPrepare(run) ? (
        <PlatformSetup run={run} />
      ) : (
        !candidates.length && (
          <>
            <p>
              Private build only. Prepare and approve a signed candidate for{" "}
              {run.commit.slice(0, 10)} before publishing.
            </p>
            {setup.error ? (
              <button className="b" onClick={() => void setup.refetch()}>
                Retry website setup
              </button>
            ) : setup.isPending ? (
              <p role="status">Checking website setup…</p>
            ) : (
              <DesktopDestination
                sourceCommit={run.commit}
                app={run.scenario}
                profile={profile}
                candidate={
                  setup.data.shops.find((s) => s.id === "website")
                    ?.desktop_candidate
                }
              />
            )}
          </>
        )
      )}
      <button
        className="b sm"
        disabled={query.isFetching || publish.isPending}
        onClick={() => void query.refetch()}
      >
        Refresh candidates
      </button>
    </>
  );
}

export function PublicationReceipt({ op, run }: { op: string; run: Build }) {
  const [, go] = useSearchParams();
  const standing = useQuery({
    queryKey: ["build-receipt", op, run.id],
    retry: false,
    queryFn: async () => {
      const operation = await getReleaseOperation(op);
      if (
        operation.operation_id !== op ||
        !operation.release_id ||
        !operation.idempotency_key
      )
        throw new Error("Missing operation identity.");
      const [decision, release] = await Promise.all([
        request<{ review: string; accepted: boolean; platforms?: string[] }>(
          "builds/" +
            encodeURIComponent(run.id) +
            "/review/" +
            encodeURIComponent(operation.idempotency_key),
        ),
        getRelease(operation.release_id),
      ]);
      if (
        !release ||
        release.id !== operation.release_id ||
        release.profile_id !== operation.profile_id ||
        release.git_commit_hash !== run.commit ||
        release.release_version !== run.version ||
        release.readiness_review_key !== decision.review
      )
        throw new Error("This receipt belongs to another release.");
      return {
        operation,
        release,
        decision,
        platforms: reviewedDownloads(run, decision.platforms),
      };
    },
    refetchInterval: (q) =>
      ["running", "queued"].includes(q.state.data?.operation.status || "")
        ? 3000
        : false,
  });
  const data = standing.error ? undefined : standing.data;
  const done =
    data?.operation.status === "complete" &&
    data.release.status === "published" &&
    !!data.release.candidate_id &&
    !!data.release.destination_revision_id &&
    data.platforms.every((p) =>
      data.release.publication_receipts?.some(
        (r) =>
          matchTarget(run, p, r.target_id) &&
          r.candidate_id === data.release.candidate_id &&
          r.destination_revision_id === data.release.destination_revision_id &&
          r.external_receipt &&
          [
            "published",
            "verified",
            "RECEIPT_OUTCOME_PUBLISHED",
            "RECEIPT_OUTCOME_VERIFIED",
          ].includes(r.outcome),
      ),
    );
  const home = () => go({ page: "street" });
  return (
    <Folio
      page={done ? "done" : "review"}
      title={done ? "Published" : "Release status"}
      sub={run.scenario + " · v" + run.version}
      back={home}
    >
      {standing.error ? (
        <>
          <p role="alert">{standing.error.message}</p>
          <button className="b" onClick={() => void standing.refetch()}>
            Check status
          </button>
        </>
      ) : !data ? (
        <p role="status">Checking publication…</p>
      ) : (
        <>
          <div className="drow">
            {done ? <CheckCircle2 /> : <Package />}
            <div>
              <strong>
                {data.release.channel} ·{" "}
                {data.release.status === "published" && !done
                  ? "Confirming publication"
                  : data.release.status}
              </strong>
              <small>
                {downloadNames(data.platforms)} ·{" "}
                {data.operation.active_stage || data.operation.status}
                {data.decision.accepted ? " · Exceptions accepted" : ""}
              </small>
            </div>
          </div>
          {data.operation.error && <p role="alert">{data.operation.error}</p>}
          {!done && (
            <button
              className="b"
              disabled={standing.isFetching}
              onClick={() => void standing.refetch()}
            >
              Check status
            </button>
          )}
          <div className="dbtn">
            <button className="b pri" onClick={home}>
              The street
            </button>
            <Link
              className="b"
              to={"/releases/" + encodeURIComponent(data.release.id)}
            >
              Release details and recovery
            </Link>
          </div>
        </>
      )}
    </Folio>
  );
}
