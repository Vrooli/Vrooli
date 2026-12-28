import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  questions,
  deviceTarget,
  type Outcome,
  type Observations,
} from "./deviceTargets";
import {
  devicePath as path,
  checkLink,
  failedSteps,
  useChecks,
  type DeviceCheck,
  type Report,
} from "./deviceReports";
import { request } from "./shops";
import { Waiting } from "./feedback";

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

export function OriginalCheck({
  check,
  id,
}: {
  check: DeviceCheck;
  id: string;
}) {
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

export function ReportForm({ check }: { check: DeviceCheck }) {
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
        queryKey: ["shops", app, profile],
        exact: true,
      });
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
        {save.isPending ? (
          <Waiting since={save.submittedAt}>Saving observations…</Waiting>
        ) : (
          "Save my observations"
        )}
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

export function ObservationSummary({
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
