import { useQuery } from "@tanstack/react-query";
import { request } from "./shops";

export type SupportWalk = {
  walk_id: string;
  version: string;
  digest: string;
  shop: string;
  platform: string;
  step: string;
  task_id?: string;
  state: "failed" | "passed" | "unchecked";
  latest_version?: string;
  latest_digest?: string;
  latest_walk_id?: string;
};

const steps = new Map([
  ["finds", "Finding the app"],
  ["gets", "Download"],
  ["opens", "Opening the app"],
  ["pays", "Checkout"],
  ["updates", "Updating the app"],
  ["leaves", "Cancellation, refund or removal"],
]);

function failure(walk: SupportWalk) {
  const platform = walk.platform === "linux" ? "Linux" : walk.platform;
  return [steps.get(walk.step) ?? walk.step, platform, walk.version].join(" · ");
}

export function RepairEvidence({ walk }: { walk: SupportWalk }) {
  const latest = walk.latest_version ? " on " + walk.latest_version : "";
  return (
    <details className="repair-evidence">
      <summary>
        <b>
          {walk.state === "passed"
            ? "Passed" + latest
            : walk.state === "failed"
              ? "Still failing" + latest
              : "No comparable result"}
        </b>
        {" · "}
        {failure(walk)}
      </summary>
      <div>
        Original failure <code>{walk.walk_id}</code> · <code>{walk.digest}</code>
      </div>
      {walk.task_id && (
        <div>
          Agent Manager task <code>{walk.task_id}</code>
        </div>
      )}
      {walk.latest_walk_id && walk.latest_walk_id !== walk.walk_id && (
        <div>
          Latest check <code>{walk.latest_walk_id}</code> ·{" "}
          <code>{walk.latest_digest}</code>
        </div>
      )}
    </details>
  );
}

export function SupportCheck({
  app,
  shop,
  linked,
  value,
  onChange,
}: {
  app: string;
  shop: string;
  linked?: SupportWalk;
  value: string;
  onChange: (id: string) => void;
}) {
  const checks = useQuery({
    queryKey: ["supportChecks", app, shop],
    queryFn: () =>
      request<{ walks: SupportWalk[] }>(
        "business/people/repairs?" +
          new URLSearchParams({ app, shop }).toString(),
      ),
    retry: false,
  });
  // A saved link can predate the window of recent failures.
  const walks = new Map((checks.data?.walks ?? []).map((w) => [w.walk_id, w]));
  if (linked) walks.set(linked.walk_id, linked);
  return (
    <>
      <label className="wish-label">
        Failed shopper check
        <select
          value={value}
          onChange={(e) => onChange(e.target.value)}
          disabled={!value && !walks.size}
        >
          <option value="">No linked check</option>
          {value && !walks.has(value) && <option value={value}>{value}</option>}
          {Array.from(walks.values(), (w) => (
            <option key={w.walk_id} value={w.walk_id}>
              {failure(w)} · {w.walk_id}
            </option>
          ))}
        </select>
      </label>
      {checks.isPending ? (
        <small role="status">Looking for failed checks…</small>
      ) : checks.isError ? (
        <div role="alert">
          Couldn’t load recent checks.{" "}
          <button className="b" onClick={() => void checks.refetch()}>
            Try again
          </button>
        </div>
      ) : (
        !walks.size && <small>No recent failures for this shop.</small>
      )}
    </>
  );
}
