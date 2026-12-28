import { useEffect, useState } from "react";
import {
  useInfiniteQuery,
  useMutation,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import { useSearchParams, Link } from "react-router-dom";
import { ArrowLeft, ArrowRight, ChevronRight, RefreshCw } from "lucide-react";
import type { ReviewResponse } from "@vrooli/proto-types/deployment-manager/v1/readiness/readiness_pb";
import type { DeploymentProfile } from "../api/profiles";
import { readinessApi } from "../api/readiness";
import { Waiting, Retry } from "./feedback";
import { Hold } from "./Hold";
import { destination, destinations } from "./destinations";
import { CheckEvidence, type CheckResult } from "./CheckEvidence";
import { readyForApproval } from "./checkResults";
import "./checks.css";

const statusNames: Record<string, string> = {
  collecting: "Collecting evidence",
  blocked: "Blocked",
  agent_review: "In review",
  approved: "Approved",
  promoted: "Released",
  superseded: "Replaced",
};
function requireMatch(review: ReviewResponse, p: DeploymentProfile) {
  if (
    !review.reviewKey ||
    review.identity?.scenario !== p.scenario ||
    review.identity.profileId !== p.id
  )
    throw new Error("These results don’t match the selected deployment.");
  return review;
}

function when(review: ReviewResponse) {
  return (
    review.updatedAt &&
    new Date(Number(review.updatedAt.seconds) * 1000).toLocaleString(
      undefined,
      { dateStyle: "medium", timeStyle: "short" },
    )
  );
}

function candidate(review: ReviewResponse) {
  const id = review.identity;
  return (
    id && (
      <>
        <strong>
          {id.targets.join(" · ")} · {id.channel}
        </strong>
        <small>
          Commit {id.candidateCommit.slice(0, 10)} · {when(review)}
        </small>
      </>
    )
  );
}

export function Checks({
  profile,
  back,
}: {
  profile: DeploymentProfile;
  back: () => void;
}) {
  const [params, navigate] = useSearchParams();
  const active = params.get("review") || "";
  const target = destination(profile);
  const history = useInfiniteQuery({
    queryKey: ["reviews", profile.scenario, profile.id],
    initialPageParam: "",
    queryFn: async ({ pageParam, signal }) => {
      const page = await readinessApi.listReviews(
        profile.scenario,
        profile.id,
        pageParam,
        signal,
      );
      if (page.nextPageToken && page.nextPageToken === pageParam)
        throw new Error("The service repeated the same page.");
      page.reviews.forEach((r) => requireMatch(r, profile));
      return page;
    },
    getNextPageParam: (last) => last.nextPageToken || undefined,
    retry: false,
    enabled: !active,
    refetchInterval: (q) =>
      q.state.data?.pages[0]?.reviews.some((r) => r.status === "collecting")
        ? 8000
        : false,
  });
  const reviews = history.data?.pages.flatMap((p) => p.reviews) ?? [];
  function select(key: string) {
    const next = new URLSearchParams(params);
    if (key) next.set("review", key);
    else next.delete("review");
    navigate(next);
  }
  return (
    <section className="pg nar check-history">
      <button className="back" onClick={() => (active ? select("") : back())}>
        <ArrowLeft size={20} />
        {active ? "All reviews" : "Deployments"}
      </button>
      <div className="ph0">
        <h1>Readiness checks</h1>
        <p>
          {profile.name} · {profile.id}
        </p>
      </div>
      {active ? (
        <Review key={active} profile={profile} id={active} />
      ) : (
        <>
          {history.isPending ? <Waiting>Reading saved reviews…</Waiting> : null}
          {!!reviews.length && (
            <div className="rows">
              {reviews.map((r) => (
                <button
                  className="arow"
                  key={r.reviewKey}
                  onClick={() => select(r.reviewKey)}
                >
                  <span>{candidate(r)}</span>
                  <b>{statusNames[r.status] || r.status}</b>
                  <ChevronRight size={18} />
                </button>
              ))}
            </div>
          )}
          {history.error ? (
            <Retry
              title="Couldn’t load reviews"
              error={history.error}
              retry={() =>
                void (history.isFetchNextPageError
                  ? history.fetchNextPage()
                  : history.refetch())
              }
            />
          ) : history.hasNextPage ? (
            <button
              className="b"
              disabled={history.isFetching}
              onClick={() => void history.fetchNextPage()}
            >
              {history.isFetchingNextPage ? "Loading…" : "Older reviews"}
            </button>
          ) : (
            history.isSuccess &&
            !reviews.length && (
              <div className="checks-empty">
                <h2>No build has been reviewed yet</h2>
                <p>
                  Prepare a specific build to check its release requirements.
                  Results stay with the build, destination and channel you
                  selected.
                </p>
              </div>
            )
          )}
          <div className="check-actions">
            <Link
              className="b pri"
              to={
                "?" +
                new URLSearchParams({
                  page: target === "desktop" ? "street" : target || "versions",
                  app: profile.scenario,
                  profile: profile.id,
                  ...(target === "desktop" ? { shop: "website" } : {}),
                }).toString()
              }
            >
              {target ? "Open " + destinations[target].name : "See versions"}{" "}
              <ArrowRight size={17} />
            </Link>
            <button
              className="b"
              disabled={history.isFetching}
              onClick={() => void history.refetch()}
            >
              <RefreshCw size={16} />
              {history.isFetching ? "Checking…" : "Refresh"}
            </button>
          </div>
        </>
      )}
    </section>
  );
}

function Review({ profile, id }: { profile: DeploymentProfile; id: string }) {
  const client = useQueryClient();
  const queryKey = ["review", profile.id, id];
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const timer = setInterval(() => setNow(Date.now()), 15000);
    return () => clearInterval(timer);
  }, []);
  const result = useQuery({
    queryKey,
    retry: false,
    queryFn: async () => {
      const review = requireMatch(await readinessApi.getReview(id), profile);
      if (review.reviewKey !== id)
        throw new Error("The review changed. Select it again.");
      return review;
    },
    refetchInterval: (q) =>
      q.state.data?.status === "collecting" ? 6000 : false,
  });
  const review = result.data;
  const decide = useMutation({
    mutationFn: async (action: "sync" | "approve" | CheckResult) => {
      if (!review?.identity || review.reviewKey !== id)
        throw new Error("Reload the review before deciding.");
      if (action === "approve" && !readyForApproval(review, Date.now()))
        throw new Error("These checks changed or expired. Refresh the saved review.");
      const next =
        typeof action === "object"
          ? await readinessApi.recordCheck(
              id,
              action.criterionId,
              action.verdict,
              action.reference,
            )
          : action === "sync"
            ? await readinessApi.syncGoal(id)
            : await readinessApi.approveReview({
                reviewKey: id,
                identity: review.identity,
                actor: "workspace",
              });
      if (next.reviewKey !== id)
        throw new Error("Couldn’t confirm this review.");
      return requireMatch(next, profile);
    },
    onSuccess: (r) => {
      client.setQueryData(queryKey, r);
      void client.invalidateQueries({ queryKey: ["release-activity"] });
      void client.invalidateQueries({
        queryKey: ["reviews", profile.scenario, profile.id],
      });
    },
  });
  function refresh() {
    decide.reset();
    void result.refetch();
  }
  if (result.error)
    return (
      <Retry
        title="Couldn’t read this review"
        error={result.error}
        retry={refresh}
      />
    );
  if (!review?.identity) return <Waiting>Reading evidence…</Waiting>;
  const identity = review.identity;
  const pending = decide.isPending || result.isFetching;
  const unresolved = !readyForApproval(review, now);
  return (
    <>
      <div className="review-head">
        <div>
          <h2>{statusNames[review.status] || review.status}</h2>
          {candidate(review)}
        </div>
        <button className="b sm" disabled={pending} onClick={refresh}>
          <RefreshCw size={16} />
          {result.isFetching ? "Checking…" : "Refresh"}
        </button>
      </div>
      <details className="check-key">
        <summary>Build and destination</summary>
        <dl>
          {[
            ["Source", identity.candidateCommit],
            ["Artifact", identity.artifactDigest],
            ["Candidate", identity.candidateId],
            ["Destination", identity.destinationRevisionId],
            ["Policy", identity.policyVersion],
            ["Review", id],
            ["Previous release", review.predecessorReleaseId],
            ["Approved by", review.approvedBy],
          ].map(([title, value]) =>
            value ? (
              <div key={title}>
                <dt>{title}</dt>
                <dd>{value}</dd>
              </div>
            ) : null,
          )}
        </dl>
      </details>
      {review.status === "collecting" && (
        <p role="status">
          Waiting for evidence. This page checks for new results every six
          seconds.
        </p>
      )}
      {decide.isSuccess && typeof decide.variables === "object" && (
        <p role="status" className="goal-state">
          Observation saved for this build.
        </p>
      )}
      <CheckEvidence
        review={review}
        now={now}
        busy={pending || !!decide.error}
        save={(observation) => decide.mutate(observation)}
      />
      {review.goalRef && (
        <div className="goal-state">
          <h3>Independent review</h3>
          <p>{review.goalRef}</p>
          {review.goalClosedAt ? (
            <p>Closure confirmed.</p>
          ) : (
            <>
              <p>Check whether the assigned work has been completed.</p>
              <button
                className="b"
                disabled={pending || !!decide.error}
                onClick={() => decide.mutate("sync")}
              >
                Check completion
              </button>
            </>
          )}
        </div>
      )}
      {review.status === "agent_review" &&
        (!review.goalRef || review.goalClosedAt) &&
        (unresolved ? (
          <p className="goal-state">
            Resolve the remaining checks before approving this build.
          </p>
        ) : (
          <div className="goal-state">
            <h3>Approve this build?</h3>
            <p>
              Confirm {identity.candidateCommit.slice(0, 10)} for{" "}
              {identity.targets.join(", ")} on {identity.channel}. Approval is
              recorded separately from publication.
            </p>
            <Hold
              label="approve readiness"
              disabled={pending || !!decide.error || unresolved}
              confirm={() => decide.mutate("approve")}
            />
          </div>
        ))}
      {decide.isPending && (
        <Waiting since={decide.submittedAt}>
          {typeof decide.variables === "object"
            ? "Saving your observation…"
            : decide.variables === "sync"
              ? "Checking completion…"
              : "Verifying evidence and saving approval…"}
        </Waiting>
      )}
      {decide.error && (
        <Retry
          title="Couldn’t confirm the decision. Reload the saved review."
          error={decide.error}
          retry={refresh}
        />
      )}
    </>
  );
}
