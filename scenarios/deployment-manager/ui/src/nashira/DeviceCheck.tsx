import {
  channels,
  deviceTarget,
  questions,
  type Observations,
} from "./deviceTargets";
import { useState, type FormEvent } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Copy, Monitor, Smartphone } from "lucide-react";
import { request } from "./shops";
import { Waiting } from "./feedback";
import { usePackageReport } from "./usePackageReport";
import {
  devicePath as path,
  checkLink,
  failedSteps,
  useChecks,
  type DeviceCheck,
  type Scope,
} from "./deviceReports";
import {
  OriginalCheck,
  ObservationSummary,
  ReportForm,
} from "./DeviceObservations";
import "./device-check.css";

function Handoff({ check }: { check: DeviceCheck }) {
  const [status, setStatus] = useState("");
  const href = checkLink(check);
  return (
    <div className="device-handoff">
      <a href={href}>View check</a>
      {!check.report && (
        <button
          type="button"
          className="b"
          onClick={async () => {
            try {
              await navigator.clipboard.writeText(href);
              setStatus("Link copied");
            } catch {
              setStatus("Copy the View check link from your browser.");
            }
          }}
        >
          <Copy size={16} />
          Copy link
        </button>
      )}
      <span role="status">{status}</span>
    </div>
  );
}
function versionLabel(c: DeviceCheck) {
  return channels[c.channel] + " · " + c.version;
}
// A previously used computer is context, not a product defect.
const issues = {
  install: "Installation failed",
  launch: "App didn’t open",
  access: "Feature unavailable",
  update: "Update failed",
  retained: "Saved work missing",
  identity: "Different app name or icon",
  integrity: "Integrity check failed",
  no_warning: "Unexpected system warning",
  unattended: "Manual workaround needed",
} satisfies Record<Exclude<keyof Observations, "clean_start">, string>;

function RecurringIssues({ checks }: { checks: DeviceCheck[] }) {
  const groups = new Map<
    string,
    { issue: string; build: string; reports: DeviceCheck[] }
  >();
  for (const check of checks) {
    if (!check.report) continue;
    for (const [field] of questions(check.shop)) {
      if (field === "clean_start" || check.report[field] !== "failed") continue;
      const from =
        field === "update" || field === "retained"
          ? check.report.previous_version
          : undefined;
      const key = JSON.stringify([
        check.channel,
        check.version,
        check.digest,
        field,
        from,
      ]);
      const group = groups.get(key) ?? {
        issue: issues[field],
        build:
          versionLabel(check) +
          " · " +
          check.digest.slice(0, 12) +
          (from ? " · from " + from : ""),
        reports: [] as DeviceCheck[],
      };
      group.reports.push(check);
      groups.set(key, group);
    }
  }
  const repeated = [...groups]
    .filter(([, g]) => g.reports.length > 1)
    .sort(([, a], [, b]) => b.reports.length - a.reports.length);
  if (!repeated.length) return null;
  return (
    <section className="device-issues" aria-label="Recurring issues">
      <h3>Recurring issues</h3>
      <p>
        Each check counts once per issue. One person can submit several checks.
      </p>
      {repeated.map(([key, { issue, build, reports }]) => (
        <details key={key}>
          <summary>
            {issue} · {reports.length} reports
            <small>{build}</small>
          </summary>
          {reports.map((c) => (
            <p key={c.id}>
              <a href={checkLink(c)}>
                {c.report?.name} · {c.report?.system}
                {c.report?.previous_version &&
                  " · from " + c.report.previous_version}
              </a>
            </p>
          ))}
        </details>
      ))}
    </section>
  );
}

function CheckList({
  scope,
  version,
  digest,
  publicRelease,
}: {
  scope: Scope;
  publicRelease?: boolean;
  version?: string;
  digest?: string;
}) {
  const checks = useChecks(scope);
  const client = useQueryClient();
  const create = useMutation({
    mutationFn: (body: Record<string, string>) =>
      request<DeviceCheck>(path, body),
    retry: false,
    onSuccess: (check) => {
      client.setQueryData<DeviceCheck[]>([path, scope, ""], (rows) => [
        check,
        ...(rows ?? []).filter((r) => r.id !== check.id),
      ]);
      void client.invalidateQueries({
        queryKey: ["shops", scope.app, scope.profile],
        exact: true,
      });
    },
  });
  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const form = new FormData(event.currentTarget);
    function value(key: string) {
      const field = form.get(key);
      return typeof field === "string" ? field : "";
    }
    create.mutate({
      ...scope,
      version: value("version").trim(),
      digest: value("digest")
        .trim()
        .replace(/^sha256:/i, "")
        .toLowerCase(),
      channel: value("channel"),
      ...(value("recheck_of") ? { recheck_of: value("recheck_of") } : {}),
    });
  }
  const target = deviceTarget(scope.shop);
  // The newest package overall may be a different version. A Windows
  // check requires the latest file for the particular reported version.
  const verify = scope.shop === "win" && !!publicRelease && !!version;
  const { query: release } = usePackageReport(
    scope.app,
    "win",
    version,
    verify,
  );
  const [channel, setChannel] = useState(
    publicRelease && target?.releaseChannel
      ? target.releaseChannel
      : target?.channels[0],
  );
  const failures = checks.data?.filter(
    (c) =>
      c.channel === channel &&
      failedSteps(c).length &&
      (!target?.packageRequired ||
        c.digest !== digest?.replace(/^sha256:/i, "").toLowerCase()),
  );
  if (!target) return null;
  return (
    <>
      <p>
        Ask another workspace member to try an approved build on {target.label}.
        Arrange access separately. This link gives no access to the app or
        workspace.
      </p>
      {target.packageRequired && (!version || !digest) ? (
        <p role="status">
          Import a completed desktop package report before creating a link.
        </p>
      ) : verify && release.isPending ? (
        <Waiting>Checking the Windows package…</Waiting>
      ) : verify && release.isError ? (
        <p role="alert">
          Couldn’t check the Windows package.{" "}
          <button className="b" onClick={() => void release.refetch()}>
            Retry package check
          </button>
        </p>
      ) : verify &&
        (release.data?.status !== "local_only" ||
          release.data.shop !== "win" ||
          release.data.app !== scope.app ||
          release.data.version !== version ||
          release.data.sha256 !== digest) ? (
        <p role="status">
          The latest MSIX for {version} doesn’t match the reported release. New
          links require a matching package. Confirm the file in Partner Center
          before updating the store status.
        </p>
      ) : (
        <form key={digest} className="device-form" onSubmit={submit}>
          <label>
            Channel
            <select
              name="channel"
              value={channel}
              onChange={(e) =>
                setChannel(target.channels.find((c) => c === e.target.value))
              }
            >
              {target.channels.map((key) => (
                <option key={key} value={key}>
                  {channels[key]}
                </option>
              ))}
            </select>
          </label>
          {!!failures?.length && (
            <label>
              Compare with an earlier failure
              <select key={channel} name="recheck_of">
                <option value="">New independent check</option>
                {failures.map((c) => (
                  <option key={c.id} value={c.id}>
                    {c.report?.name} · {c.report?.system} · {c.version} ·{" "}
                    {c.digest.slice(0, 8)} ·{" "}
                    {new Date(
                      c.report?.reported_at ?? c.created_at,
                    ).toLocaleString()}
                  </option>
                ))}
              </select>
              <small>
                For a repair, use a different file and send the link to the
                original tester.
              </small>
            </label>
          )}
          <label>
            Build version
            <input
              readOnly={target.packageRequired}
              name="version"
              required
              maxLength={64}
              defaultValue={version}
            />
          </label>
          <label>
            Build SHA-256
            <input
              required
              readOnly={target.packageRequired}
              name="digest"
              autoCapitalize="none"
              spellCheck={false}
              defaultValue={digest}
              pattern="(sha256:)?[a-fA-F0-9]{64}"
              title="Enter the 64 hexadecimal digits from the build receipt."
            />
          </label>
          <button
            className="b pri"
            disabled={create.isPending || checks.isPending || checks.isError}
          >
            {create.isPending ? (
              <Waiting since={create.submittedAt}>Creating check link…</Waiting>
            ) : (
              "Create check link"
            )}
          </button>
          {create.isError && (
            <p role="alert">Couldn’t create the link. {create.error.message}</p>
          )}
        </form>
      )}
      {checks.isPending && <Waiting>Loading device checks…</Waiting>}
      {checks.isError && (
        <button className="b" onClick={() => void checks.refetch()}>
          Retry loading checks
        </button>
      )}
      {checks.data && <RecurringIssues checks={checks.data} />}
      {checks.data?.map((c) => (
        <article key={c.id}>
          <b>
            {versionLabel(c)}
            {c.recheck_of && " · Repair check"}
          </b>
          <small>
            {c.report
              ? "Checked by " + c.report.name
              : "Waiting for another person"}{" "}
            · {new Date(c.created_at).toLocaleDateString()}
          </small>
          <small>SHA-256 · {c.digest.slice(0, 12)}…</small>
          <Handoff check={c} />
        </article>
      ))}
    </>
  );
}
export function DeviceChecks({
  app,
  profile,
  shop,
  version,
  digest,
  publicRelease,
}: Scope & { version?: string; digest?: string; publicRelease?: boolean }) {
  const [open, setOpen] = useState(false);
  const target = deviceTarget(shop);
  if (!target) return null;
  const Icon = target.desktop ? Monitor : Smartphone;
  return (
    <details
      id="device-checks"
      tabIndex={-1}
      className="device-check"
      onToggle={(e) => setOpen(e.currentTarget.open)}
    >
      <summary>
        <Icon size={19} />
        Check on {target.label}
      </summary>
      {open && (
        <CheckList
          key={JSON.stringify([
            app,
            profile,
            shop,
            version,
            digest,
            publicRelease,
          ])}
          publicRelease={publicRelease}
          scope={{ app, profile, shop }}
          version={version}
          digest={digest}
        />
      )}
    </details>
  );
}

export function DeviceCheckPage({
  scope,
  id,
  name,
  back,
}: {
  scope: Scope;
  id: string;
  name: string;
  back: () => void;
}) {
  const checks = useChecks(scope, id);
  const check = checks.data?.find(
    (c) =>
      c.id === id &&
      c.app === scope.app &&
      c.shop === scope.shop &&
      c.profile === scope.profile,
  );
  return (
    <section className="pg nar">
      <button className="b txt" onClick={back}>
        ← Back to shop
      </button>
      <h1>
        {name} · {deviceTarget(scope.shop)?.desktop ? "Desktop" : "Phone"} check
      </h1>
      <div className="device-check">
        {checks.isPending ? (
          <p role="status">Reading this check…</p>
        ) : checks.isError ? (
          <button className="b" onClick={() => void checks.refetch()}>
            Retry loading this check
          </button>
        ) : !check ? (
          <p>This check is unavailable. Ask for a new link.</p>
        ) : (
          <>
            <h2>{versionLabel(check)}</h2>
            <details>
              <summary>Build SHA-256</summary>
              <code>{check.digest}</code>
            </details>
            {check.recheck_of && (
              <OriginalCheck check={check} id={check.recheck_of} />
            )}
            {check.report ? (
              <ObservationSummary shop={scope.shop} report={check.report} />
            ) : check.can_report ? (
              <ReportForm check={check} />
            ) : (
              <>
                <p>
                  Another workspace member with write access needs to complete
                  this check.
                </p>
                <Handoff check={check} />
              </>
            )}
          </>
        )}
      </div>
    </section>
  );
}
