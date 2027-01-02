import { ReleaseDestinations } from "./ReleaseDestinations";
import { downloadNames } from "./releaseTargets";
import { useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { ArrowRight, CheckCircle2, ChevronRight } from "lucide-react";
import { useMutation, useQuery } from "@tanstack/react-query";
import { Folio } from "./Folio";
import { getBuild, startBuild, type Build } from "./builds";
import { useAssignment } from "./useAssignment";
import { PublishBuild, PublicationReceipt } from "./PublishBuild";

type Issue = {
  title: string;
  detail: string;
  status: string;
  blocking?: boolean;
  evidence?: string;
};

function checks(build: Build): Issue[] {
  const issues: Issue[] = [];
  for (const id of build.platforms) {
    const track = build.tracks.find((t) => t.id === id);
    const title = track?.name || id;
    if (track?.state !== "completed" || !track.artifacts?.length) {
      issues.push({
        title,
        detail: track?.message || "No verified package",
        status: "Blocked",
        blocking: true,
      });
    } else if (track.reports?.some((report) => !report.passed)) {
      issues.push({
        title,
        detail: "Install or launch failed",
        status: "Failed",
      });
    } else if (build.gaps.includes(id)) {
      issues.push({
        title,
        detail: build.devices[id]?.length
          ? "Manual test pending"
          : "No device test",
        status: "Untested",
      });
    }
  }
  const suite = build.tracks.find((t) => t.id === "test-genie");
  const phases = (suite?.steps ?? []).filter((s) => s.state !== "completed");
  for (const phase of phases) {
    const finding = suite?.findings?.[phase.id];
    const evidence = [
      finding?.blockers
        ? String(finding.blockers) +
          (finding.blockers === 1 ? " blocker" : " blockers")
        : "",
      finding?.errors
        ? String(finding.errors) + (finding.errors === 1 ? " error" : " errors")
        : "",
      ...(finding?.codes ?? []).slice(0, 3),
    ]
      .filter(Boolean)
      .join(" · ");
    issues.push({
      evidence,
      title: phase.id,
      detail:
        phase.state === "unavailable" ? "Test provider unavailable" : "Test Genie",
      status:
        phase.state === "skipped"
          ? "Skipped"
          : phase.state === "failed"
            ? "Failed"
            : "Unverified",
    });
  }
  if (
    !suite?.job_id ||
    (suite.state !== "completed" && !phases.some((s) => s.state === "failed"))
  ) {
    issues.push({
      title: "Test Genie",
      detail: suite?.message || "No suite receipt",
      status: suite?.state === "failed" ? "Failed" : "Unverified",
    });
  }
  if (!build.commit)
    issues.push({
      title: "Source revision",
      detail: "No commit recorded",
      status: "Blocked",
      blocking: true,
    });
  const order = ["Blocked", "Failed", "Untested", "Unverified", "Skipped"];
  return issues.sort(
    (a, b) => order.indexOf(a.status) - order.indexOf(b.status),
  );
}

export function ReleaseReview({ id }: { id: string }) {
  const [params, go] = useSearchParams();
  const op = params.get("operation_id");
  const query = useQuery({
    queryKey: ["build", id],
    queryFn: () => getBuild(id),
    retry: false,
    enabled: !!id,
    refetchInterval: (q) =>
      q.state.data && !q.state.data.finished_at ? 3000 : false,
  });
  const run = query.data;
  const back = () => go({ page: "building", id });
  if (query.error || !run || !run.finished_at || run.id !== id)
    return (
      <Folio
        page="review"
        title="Release checks"
        sub={run?.scenario || "Build history"}
        back={() => go({ page: "street" })}
      >
        {query.error || !id || (run && run.id !== id) ? (
          <>
            <p role="alert">Couldn’t open this build.</p>
            {id && (
              <button className="b" onClick={() => void query.refetch()}>
                Retry
              </button>
            )}
          </>
        ) : run ? (
          <button className="b pri" onClick={back}>
            Follow build
          </button>
        ) : (
          <p role="status">Reading build results…</p>
        )}
      </Folio>
    );
  if (op) return <PublicationReceipt op={op} run={run} />;
  return <Scope key={id + (run.digest ?? "")} run={run} back={back} />;
}

function Scope({ run, back }: { run: Build; back: () => void }) {
  const [scope, choose] = useState<string[]>();
  const subset = scope
    ? {
        ...run,
        platforms: scope,
        devices: Object.fromEntries(
          Object.entries(run.devices).filter(([key]) => scope.includes(key)),
        ),
      }
    : run;
  return (
    <Results
      key={scope?.join(",") ?? "all"}
      run={subset}
      back={scope ? () => choose(undefined) : back}
      choose={scope ? undefined : choose}
    />
  );
}

function Results({
  run,
  back,
  choose,
}: {
  run: Build;
  back: () => void;
  choose: ((ids: string[]) => void) | undefined;
}) {
  const [, go] = useSearchParams();
  const [selected, pick] = useState<number[]>([]);
  const [details, showDetails] = useState(false);
  const [override, waive] = useState(false);
  const [ack, accept] = useState(false);
  const issues = checks(run);
  const suiteID = run.tracks.find((t) => t.id === "test-genie")?.job_id;
  const mobile = run.platforms.some((p) => p === "android" || p === "ios");
  const blocked = mobile || issues.some((i) => i.blocking);
  const ask = useAssignment(run.scenario);
  const retry = useMutation({
    mutationFn: () => startBuild(run),
    onSuccess: (r) => go({ page: "building", id: r.id }),
  });
  return (
    <Folio
      page="review"
      title={issues.length ? "Release checks" : "Build complete"}
      sub={run.scenario + " · v" + run.version}
      count={Math.max(0, 3 - issues.length)}
      back={back}
      backLabel={choose ? "Building" : "All checks"}
    >
      {!choose && <h2>Downloads · {downloadNames(run.platforms)}</h2>}
      {choose && !override && <ReleaseDestinations run={run} choose={choose} />}
      {issues.length === 0 ? (
        <div className="drow">
          <CheckCircle2 />
          <div>
            <strong>Build checks passed</strong>
            <small>{run.platforms.join(", ")}</small>
          </div>
        </div>
      ) : (
        <>
          <h2>
            {override
              ? "Confirm exceptions"
              : String(issues.length) +
                (issues.length === 1 ? " check needs" : " checks need") +
                " attention"}
          </h2>
          <p>
            {override
              ? "These results will stay on the release record."
              : "Select specific checks to fix, or resolve them together."}
          </p>
          {issues.length > 5 && issues.some((issue) => issue.evidence) && (
            <button
              className="b"
              aria-expanded={details}
              aria-controls="release-results"
              onClick={() => showDetails(!details)}
            >
              {details ? "Hide findings" : "Show findings"}
            </button>
          )}
          <div
            id="release-results"
            className={issues.length > 5 ? "release-results" : undefined}
          >
            {issues.map((issue, i) => (
              <label className="exception" key={i}>
                {!override && (
                  <input
                    type="checkbox"
                    checked={selected.includes(i)}
                    onChange={() =>
                      pick(
                        selected.includes(i)
                          ? selected.filter((v) => v !== i)
                          : [...selected, i],
                      )
                    }
                  />
                )}
                <span>
                  <b>{issue.title}</b>
                  <small>{issue.detail}</small>
                  {issue.evidence && (issues.length <= 5 || details) && (
                    <small>{issue.evidence}</small>
                  )}
                </span>
                <span
                  className={
                    issue.blocking || issue.status === "Failed"
                      ? "failtag"
                      : "warnTag"
                  }
                >
                  {issue.status}
                </span>
              </label>
            ))}
          </div>
          {!override ? (
            <>
              <div className="dbtn">
                <button
                  className="b pri"
                  onClick={() =>
                    ask(
                      "Resolve build " +
                        run.id +
                        " for " +
                        run.scenario +
                        " v" +
                        run.version +
                        " at " +
                        run.commit +
                        (suiteID ? " · Test Genie run " + suiteID : ""),
                      issues
                        .filter(
                          (_, i) => !selected.length || selected.includes(i),
                        )
                        .map((i) =>
                          [i.title, i.detail, i.status, i.evidence]
                            .filter(Boolean)
                            .join(" · "),
                        ),
                      (run.scenario === "web-console"
                        ? "Web Console"
                        : run.scenario) +
                        " · v" +
                        run.version,
                    )
                  }
                >
                  Resolve {selected.length || "all"} <ArrowRight size={18} />
                </button>
                <Link
                  className="b"
                  to={
                    "?" +
                    new URLSearchParams({
                      page: "prepare",
                      app: run.scenario,
                      from: run.id,
                    }).toString()
                  }
                >
                  Edit tests
                </Link>
                <button
                  className="b"
                  disabled={retry.isPending}
                  onClick={() => retry.mutate()}
                >
                  {retry.isPending ? "Starting…" : "Recheck"}
                </button>
              </div>
              {retry.error && <p role="alert">{retry.error.message}</p>}
              {!blocked && (
                <button className="waive" onClick={() => waive(true)}>
                  Continue with exceptions <ChevronRight size={18} />
                </button>
              )}
            </>
          ) : (
            <label>
              <input
                type="checkbox"
                checked={ack}
                onChange={() => accept(!ack)}
              />{" "}
              Accept these gaps for this release only
            </label>
          )}
        </>
      )}
      {!mobile && (!issues.length || override) && (
        <>
          <PublishBuild
            run={run}
            accepted={ack}
            disabled={!!issues.length && !ack}
          />
          {override && (
            <button
              className="b"
              onClick={() => {
                waive(false);
                accept(false);
              }}
            >
              Go back
            </button>
          )}
        </>
      )}
    </Folio>
  );
}
