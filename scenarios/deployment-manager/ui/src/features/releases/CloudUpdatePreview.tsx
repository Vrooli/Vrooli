import { at } from "./releaseFormat";

export type Preview = {
  candidate_id?: unknown;
  candidate_release_digest?: unknown;
  candidate_source_revision?: unknown;
  candidate_source_dirty?: unknown;
  candidate_trust_mode?: unknown;
  candidate_release_trust_mode?: unknown;
  candidate_release_signer_key_id?: unknown;
  candidate_signer_key_id?: unknown;
  deployment_id?: unknown;
  target_id?: unknown;
  plan_digest?: unknown;
  target_fingerprint?: unknown;
  deployment_fence?: unknown;
  current_bundle_sha256?: unknown;
  current_release_digest?: unknown;
  candidate_manifest_digest?: unknown;
  candidate_bundle_sha256?: unknown;
  candidate_bundle_size_bytes?: unknown;
  change_summary?: unknown;
  data_compatibility?: unknown;
  data_compatibility_evidence?: unknown;
  data_effects?: unknown;
  downtime_summary?: unknown;
  recovery_summary?: unknown;
  current_deployment_observed_at?: unknown;
};

function value(v: unknown): string {
  if (Array.isArray(v)) return v.map(value).join(" · ") || "None recorded";
  if (typeof v === "string") return v || "Not recorded";
  if (v == null) return "Not recorded";
  return JSON.stringify(v);
}

export function CloudUpdatePreview({
  packet: p,
  destination,
}: {
  packet: Preview;
  destination: string;
}) {
  const details = {
    "Immutable candidate release": value(p.candidate_release_digest),
    "Trust mode / signer key":
      value(p.candidate_release_trust_mode ?? p.candidate_trust_mode) +
      " / " +
      value(p.candidate_release_signer_key_id ?? p.candidate_signer_key_id),
    "Candidate manifest / bundle":
      value(p.candidate_manifest_digest) +
      " / " +
      value(p.candidate_bundle_sha256) +
      " (" +
      value(p.candidate_bundle_size_bytes) +
      " bytes)",
    "Target fingerprint / deployment fence":
      value(p.target_fingerprint) + " / " + value(p.deployment_fence),
    "Plan digest": value(p.plan_digest),
  };
  return (
    <>
      <div className="rd-preview">
        <section role="group" aria-label="Candidate identity">
          <h4>What changes</h4>
          <p>{value(p.change_summary)}</p>
          <code>{value(p.candidate_id)}</code>
          <p>
            Source revision <code>{value(p.candidate_source_revision)}</code> ·{" "}
            {p.candidate_source_dirty === false ? "clean" : "unconfirmed"}
          </p>
        </section>
        <section role="group" aria-label="Destination identity">
          <h4>Destination</h4>
          <p>{destination}</p>
          <p>
            Deployment <code>{value(p.deployment_id)}</code>
          </p>
          <p>
            Target <code>{value(p.target_id)}</code>
          </p>
        </section>
        <section
          role="group"
          aria-label="Data change and compatibility"
          className="rd-span"
        >
          <h4>Data change</h4>
          <p>{value(p.data_effects)}</p>
          <p>
            Declared {value(p.data_compatibility)} ·{" "}
            {value(p.data_compatibility_evidence)}
          </p>
        </section>
        <section role="group" aria-label="Expected interruption">
          <h4>Expected interruption</h4>
          <p>{value(p.downtime_summary)}</p>
        </section>
        <section role="group" aria-label="Recovery plan">
          <h4>Recovery plan</h4>
          <p>{value(p.recovery_summary)}</p>
        </section>
        <section role="group" aria-label="Recorded serving baseline" className="rd-span">
          <h4>Last recorded serving baseline</h4>
          <p>
            Release <code>{value(p.current_release_digest)}</code>
          </p>
          <p>
            Bundle <code>{value(p.current_bundle_sha256)}</code>
          </p>
          <p>
            Recorded {at(value(p.current_deployment_observed_at))} · deployment record
            only. Check current health separately.
          </p>
        </section>
      </div>
      <details>
        <summary>Exact release and plan identities</summary>
        <dl className="rd-preview">
          {Object.entries(details).map(([label, text]) => (
            <div key={label}>
              <dt>{label}</dt>
              <dd>
                <code>{text}</code>
              </dd>
            </div>
          ))}
        </dl>
        <pre>{JSON.stringify(p, null, 2)}</pre>
      </details>
      <p className="mut">
        S2C verifies the source release and reads the target’s active release pointer and
        bundle hash. The succeeded Test Genie receipt separately proves customer journey
        qualification for the signed build. You declare data compatibility here. Changing
        a declaration requires a new preview.
      </p>
    </>
  );
}
