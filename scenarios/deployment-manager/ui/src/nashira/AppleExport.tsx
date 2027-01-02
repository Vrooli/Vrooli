import { useMutation, useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { CheckCircle2, FileKey, RefreshCw } from "lucide-react";
import { request } from "./shops";
import { Waiting } from "./feedback";
import "./apple-export.css";

interface Identity {
  app_name: string;
  team_id: string;
  bundle_id: string;
  version_name: string;
  version_code: string;
}
interface Plan extends Identity {
  fingerprint: string;
  source_sha256: string;
  icon_sha256: string;
}
interface Review {
  plan: Plan;
  review_id: string;
}
interface ExportRecord {
  state: "running" | "unknown" | "verified";
  plan: Plan;
  receipt?: { sha256: string; path: string; bytes: number; created_at: string };
}
interface Status {
  missing: string[];
  latest?: ExportRecord;
}

interface Props {
  app: string;
  name: string;
  profile: string;
  onAgent: (tasks: string[]) => void;
  onReview: (ipa: { version: string; sha256: string }) => void;
}

function ExportReceipt({
  record,
  onReview,
}: {
  record: ExportRecord;
  onReview: (ipa: { version: string; sha256: string }) => void;
}) {
  if (record.state === "running")
    return <Waiting>Exporting on the signing Mac…</Waiting>;
  if (record.state !== "verified" || !record.receipt)
    return (
      <p role="alert">
        The last export couldn’t be verified. Check the signing Mac before
        trying again.
      </p>
    );
  const { plan, receipt } = record;
  return (
    <section className="ipa-receipt">
      <h2>
        <CheckCircle2 size={22} /> IPA verified
      </h2>
      <p>
        {plan.app_name} · {plan.version_name} ({plan.version_code}) ·{" "}
        {new Date(receipt.created_at).toLocaleString()}
      </p>
      <b>File on the signing Mac</b>
      <code>{receipt.path}</code>
      <b>SHA-256</b>
      <code>{receipt.sha256}</code>
      <p>
        This operation only exports the IPA. Upload separately in App Store
        Connect.
      </p>
      <button
        className="b"
        onClick={() =>
          onReview({ version: plan.version_name, sha256: receipt.sha256 })
        }
      >
        Review submission
      </button>
    </section>
  );
}

export function AppleExport({ app, name, profile, onReview, onAgent }: Props) {
  const path =
    "shops/ios/export?" + new URLSearchParams({ app, profile }).toString();
  const status = useQuery({
    queryKey: [path],
    queryFn: () => request<Status>(path),
    retry: false,
    refetchInterval: (q) =>
      q.state.data?.latest?.state === "running" ? 4000 : false,
  });
  const [draft, set] = useState<Identity>({
    app_name: name,
    team_id: "",
    bundle_id: "",
    version_name: "",
    version_code: "",
  });
  const [confirm, approve] = useState(false);
  const check = useMutation({
    mutationFn: () =>
      request<Review>(path, { action: "review", identity: draft }),
    retry: false,
  });
  const sign = useMutation({
    mutationFn: (id: string) =>
      request<ExportRecord>(path, {
        action: "export",
        review_id: id,
        confirm_signing: true,
      }),
    retry: false,
    onSettled: () => {
      check.reset();
      approve(false);
      void status.refetch();
    },
  });
  const plan = check.data?.plan;
  const latest = sign.data ?? status.data?.latest;
  if (status.isPending)
    return <Waiting>Checking Apple signing requirements…</Waiting>;
  if (status.error)
    return (
      <p role="alert">
        {status.error.message}{" "}
        <button className="b" onClick={() => void status.refetch()}>
          Retry
        </button>
      </p>
    );
  if (sign.isPending)
    return (
      <Waiting since={sign.submittedAt}>
        Signing and checking the IPA on the Mac…
      </Waiting>
    );
  const fields = [
    ["app_name", "Display name", "Clock"],
    ["team_id", "Apple team ID", "AB12CD34EF"],
    ["bundle_id", "Registered bundle ID", "org.example.clock"],
    ["version_name", "Version", "1.2.3"],
    ["version_code", "Build number", "42"],
  ] as const;
  return (
    <div className="ipa">
      {latest && <ExportReceipt record={latest} onReview={onReview} />}
      {sign.error && <p role="alert">{sign.error.message}</p>}
      {status.data.missing.length > 0 ? (
        <>
          <h2>Before signing</h2>
          {status.data.missing.map((issue) => (
            <div className="drow" key={issue}>
              <FileKey size={22} />
              <span>{issue}</span>
            </div>
          ))}
          <div className="dbtn">
            <button
              className="b pri"
              onClick={() => void status.refetch()}
              disabled={status.isFetching}
            >
              <RefreshCw size={18} />
              Check again
            </button>
            <button
              className="b"
              onClick={() =>
                onAgent(status.data.missing.map((x) => "App Store · " + x))
              }
            >
              Ask an agent
            </button>
          </div>
        </>
      ) : latest?.state === "running" ? null : plan && check.data ? (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (confirm && check.data) sign.mutate(check.data.review_id);
          }}
        >
          <h2>Confirm this export</h2>
          {fields.map(([key, label]) => (
            <div className="drow" key={key}>
              <span>{label}</span>
              <strong>{plan[key]}</strong>
            </div>
          ))}
          <b>Certificate SHA-256</b>
          <code>{plan.fingerprint}</code>
          <details>
            <summary>Reviewed web bundle and icon</summary>
            <b>Web bundle SHA-256</b>
            <code>{plan.source_sha256}</code>
            <b>Icon SHA-256</b>
            <code>{plan.icon_sha256}</code>
          </details>
          <label>
            <input
              type="checkbox"
              required
              checked={confirm}
              onChange={(e) => approve(e.target.checked)}
            />
            I authorize Xcode to sign this build for the displayed team. Check
            the resulting certificate against the fingerprint above.
          </label>
          <p>Approval expires in 10 minutes. No upload or submission.</p>
          <div className="dbtn">
            <button className="b pri" disabled={!confirm}>
              Sign and export IPA
            </button>
            <button
              type="button"
              className="b"
              onClick={() => {
                check.reset();
                approve(false);
              }}
            >
              Edit details
            </button>
          </div>
        </form>
      ) : (
        <form
          onSubmit={(e) => {
            e.preventDefault();
            sign.reset();
            check.mutate();
          }}
        >
          <h2>App Store identity</h2>
          <p>
            Build from <strong>{app}/ui/dist</strong>. Include an opaque 1024 ×
            1024 PNG named mobile-icon.png beside index.html.
          </p>
          {fields.map(([key, label, example]) => (
            <label className="field" key={key}>
              <span>{label}</span>
              <input
                required
                placeholder={example}
                value={draft[key]}
                maxLength={key === "team_id" ? 10 : 255}
                inputMode={key === "version_code" ? "numeric" : undefined}
                onChange={(e) => set({ ...draft, [key]: e.target.value })}
              />
            </label>
          ))}
          {check.error && <p role="alert">{check.error.message}</p>}
          <button className="b pri" disabled={check.isPending}>
            {check.isPending ? "Checking bundle…" : "Review export"}
          </button>
        </form>
      )}
    </div>
  );
}
