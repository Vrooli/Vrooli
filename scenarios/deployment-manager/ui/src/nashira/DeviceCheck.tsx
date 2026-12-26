import {
  channels,
  deviceTarget,
  questions,
  type Outcome,
  type Observations,
} from "./deviceTargets";
import { useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Copy, Monitor, Smartphone } from "lucide-react";
import { request } from "./shops";
import "./device-check.css";

const path = "shopper/device-checks";
const outcomes = {
  unchecked: "Not checked",
  passed: "Worked",
  failed: "Failed",
};

function choices(key: keyof Observations) {
  switch (key) {
    case "no_warning":
      return {
        unchecked: "Not checked",
        passed: "None",
        failed: "Warning shown",
      };
    case "unattended":
      return { unchecked: "Not checked", passed: "None", failed: "Needed" };
    case "clean_start":
      return {
        unchecked: "Not checked",
        passed: "Clean",
        failed: "Previously used",
      };
    case "identity":
      return {
        unchecked: "Not checked",
        passed: "Matched",
        failed: "Different",
      };
    case "integrity":
      return { unchecked: "Not checked", passed: "Verified", failed: "Failed" };
    default:
      return outcomes;
  }
}
type Scope = { app: string; profile: string; shop: string };
type Report = Observations & {
  name: string;
  system: string;
  previous_version?: string;
  reported_at: string;
};
type DeviceCheck = Scope & {
  id: string;
  version: string;
  digest: string;
  channel: keyof typeof channels;
  created_at: string;
  can_report: boolean;
  recheck_of?: string;
  report?: Report;
};

function useChecks(scope: Scope, id?: string) {
  const search = new URLSearchParams(scope);
  if (id) search.set("id", id);
  return useQuery({
    queryKey: [path, scope, id ?? ""],
    queryFn: () => request<DeviceCheck[]>(path + "?" + search.toString()),
    retry: false,
  });
}
function checkLink(check: DeviceCheck) {
  const url = new URL(location.href);
  url.hash = "";
  url.search = new URLSearchParams({
    page: "device-check",
    app: check.app,
    shop: check.shop,
    profile: check.profile,
    check: check.id,
  }).toString();
  return url.href;
}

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

function failedSteps(check: DeviceCheck) {
  return questions(check.shop).filter(
    ([key]) => key !== "clean_start" && check.report?.[key] === "failed",
  );
}

function OriginalCheck({ check, id }: { check: DeviceCheck; id: string }) {
  const { app, profile, shop } = check;
  const query = useChecks({ app, profile, shop }, id);
  const original = query.data?.find((c) => c.id === id);
  if (query.isPending) return <p role="status">Reading original report…</p>;
  if (!original?.report)
    return (
      <button className="b" onClick={() => void query.refetch()}>
        Retry original report
      </button>
    );
  const report = original.report;
  return (
    <article>
      <h3>Repair check</h3>
      <p>
        <a href={checkLink(original)}>Original report · {original.version}</a> ·{" "}
        {report.name} · {report.system}
      </p>
      {report.previous_version && <p>Started from {report.previous_version}</p>}
      {!check.report && (
        <p>
          Only the original tester can report. Use the same OS version and
          repeat at least one failed step. For an update problem, start from the
          same version.
        </p>
      )}
      <dl>
        {failedSteps(original).map(([key, label]) => (
          <div key={key}>
            <dt>{label}</dt>
            <dd>
              {choices(key).failed}
              {check.report &&
                " → " + choices(key)[check.report[key] ?? "unchecked"]}
            </dd>
          </div>
        ))}
      </dl>
    </article>
  );
}

function CheckList({
  scope,
  version,
  digest,
}: {
  scope: Scope;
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
  const [channel, setChannel] = useState(target?.channels[0]);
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
            Create check link
          </button>
          {create.isError && (
            <p role="alert">
              Couldn’t create the link. Check the build details and your write
              access.
            </p>
          )}
        </form>
      )}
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
}: Scope & { version?: string; digest?: string }) {
  const [open, setOpen] = useState(false);
  const target = deviceTarget(shop);
  if (!target) return null;
  const Icon = target.desktop ? Monitor : Smartphone;
  return (
    <details
      className="device-check"
      onToggle={(e) => setOpen(e.currentTarget.open)}
    >
      <summary>
        <Icon size={19} />
        Check on {target.label}
      </summary>
      {open && (
        <CheckList
          scope={{ app, profile, shop }}
          version={version}
          digest={digest}
        />
      )}
    </details>
  );
}

function ReportForm({ check }: { check: DeviceCheck }) {
  const [update, setUpdate] = useState<Outcome>("unchecked");
  const client = useQueryClient();
  const { id, app, profile, shop } = check;
  const save = useMutation({
    retry: false,
    mutationFn: (form: FormData) =>
      request<DeviceCheck>(path + "/report", {
        ...Object.fromEntries(form),
        id,
        app,
        profile,
        shop,
        previous_version:
          update === "unchecked" ? "" : form.get("previous_version"),
        retained: update === "passed" ? form.get("retained") : "unchecked",
      }),
    onSuccess: (result) => {
      client.setQueryData([path, { app, profile, shop }, id], [result]);
      void client.invalidateQueries({
        queryKey: [path, { app, profile, shop }, ""],
      });
    },
  });
  return (
    <form
      className="device-form"
      onSubmit={(event) => {
        event.preventDefault();
        save.mutate(new FormData(event.currentTarget));
      }}
    >
      <p>
        Use the approved installation source. Only record what you saw. Leave
        anything you couldn’t try as Not checked.
      </p>
      <label>
        Your display name
        <input name="name" required maxLength={64} />
      </label>
      <label>
        {deviceTarget(shop)?.desktop ? "Computer" : "Phone"} OS version
        <input
          name="system"
          required
          maxLength={64}
          placeholder={deviceTarget(shop)?.os}
        />
      </label>
      {questions(shop).map(([key, label]) =>
        key === "retained" && update !== "passed" ? null : (
          <label key={key}>
            {label}
            <select
              name={key}
              onChange={
                key === "update"
                  ? (e) => setUpdate(e.target.value as Outcome)
                  : undefined
              }
            >
              {Object.entries(choices(key)).map(([value, text]) => (
                <option key={value} value={value}>
                  {text}
                </option>
              ))}
            </select>
          </label>
        ),
      )}
      {update !== "unchecked" && (
        <label>
          Version before updating
          <input required name="previous_version" maxLength={64} />
        </label>
      )}
      <p>
        Your name and answers will be visible in this workspace. You can submit
        once. This won’t approve a release.
      </p>
      <button className="b pri" disabled={save.isPending}>
        Save my observations
      </button>
      {save.isError && (
        <p role="alert">
          Couldn’t save. Check the version and answers, then refresh to see
          whether a report already exists.
        </p>
      )}
    </form>
  );
}

function ObservationSummary({
  report,
  shop,
}: {
  report: Report;
  shop: string;
}) {
  return (
    <article>
      <h2>Checked by {report.name}</h2>
      <p>
        {report.system} · {new Date(report.reported_at).toLocaleString()}
      </p>
      {report.previous_version && (
        <p>Before the update · {report.previous_version}</p>
      )}
      <dl>
        {questions(shop).map(([key, label]) => (
          <div key={key}>
            <dt>{label}</dt>
            <dd className={report[key]}>
              {choices(key)[report[key] ?? "unchecked"]}
            </dd>
          </div>
        ))}
      </dl>
      <p>
        These are one person’s observations. Automatic checks and release
        approval are separate.
      </p>
    </article>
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
