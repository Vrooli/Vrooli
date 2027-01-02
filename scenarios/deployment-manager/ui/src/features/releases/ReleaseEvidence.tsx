import { Link } from "react-router-dom";
import { ArrowRight } from "lucide-react";
import { at, isCloudPublication, words } from "./releaseFormat";
import { Facts, Line, Status } from "./ReleaseFacts";
import type { Release, ReleaseDossier } from "../../lib/api";

export function Standing({
  dossier,
  checks,
}: {
  dossier: ReleaseDossier;
  checks?: string;
}) {
  const { health, release, review, missing_proof: missing = [] } = dossier;
  const durations = Object.entries(health.known_durations_millis ?? {});
  const alerts = health.alerts ?? [];
  const cloud = isCloudPublication(release);
  return (
    <section className="rd-stack" aria-label="Release health">
      <div className="rd-row">
        <h2>Release health</h2>
        <Status state={health.status} />
      </div>
      <small>Assessed {at(health.observed_at)}</small>
      {alerts.map((item, i) => (
        <div key={i} className="rd-warning">
          {item.target && item.target !== release.id && (
            <small>{item.target}</small>
          )}
          <strong>{item.message}</strong>
          <p>{item.next_action}</p>
        </div>
      ))}
      {missing.length > 0 && (
        <p className="rd-warning">
          <strong>Missing proof</strong>
          {missing.map(words).join(" · ")}
        </p>
      )}
      <div>
        <Line
          label={cloud ? "Cloud publication" : "Public release"}
          state={health.publication_verified ? "verified" : "unverified"}
        />
        {!cloud && (
          <Line
            label="Client updates"
            state={health.client_updates_healthy ? "healthy" : "unverified"}
          />
        )}
        <Line
          label="Release review"
          state={review?.revoked_at ? "revoked" : review?.status}
        >
          {(review?.revoked_at || review?.approved_at) && (
            <small>{at(review.revoked_at ?? review.approved_at)}</small>
          )}
        </Line>
        {health.recovery_standing && (
          <Line
            label="Recovery"
            state={health.recovery_standing.replace(":", " · ")}
          />
        )}
      </div>
      {checks && (
        <Link className="b" to={checks}>
          Readiness checks <ArrowRight size={17} aria-hidden />
        </Link>
      )}
      <details>
        <summary>
          Recovery options{durations.length > 0 && " and timing"}
        </summary>
        <Facts
          values={{
            Supported:
              health.supported_controls?.map(words).join(", ") ||
              "None reported",
            Unavailable:
              health.unsupported_controls?.map(words).join(", ") ||
              "None reported",
            ...Object.fromEntries(
              durations.map(([name, ms]) => [
                words(name),
                Number.parseInt(String(ms), 10).toLocaleString() + " ms",
              ]),
            ),
          }}
        />
      </details>
    </section>
  );
}

export function Targets({
  release,
  verify,
  disabled,
}: {
  release: Release;
  verify: () => void;
  disabled: boolean;
}) {
  if (isCloudPublication(release)) {
    const destination = release.destination_revision;
    const order = destination?.kind === "cloud-provision";
    return (
      <section className="rd-stack" aria-label="Cloud target">
        <h2>Cloud target</h2>
        <Facts
          copy
          values={{
            Deployment:
              release.deployment_id ||
              (!order ? destination?.destination_id : undefined),
            ...(order && {
              "Requested destination": destination?.destination_id,
            }),
          }}
        />
        {order && !release.deployment_id && (
          <p>No server assignment recorded.</p>
        )}
      </section>
    );
  }
  const checks = release.verification_evidence ?? [];
  const targets = release.platforms ?? [];
  const mayVerify =
    ["lpbs", "lpbs-channel"].includes(
      release.destination_revision?.kind ?? "",
    ) &&
    targets.length > 0 &&
    ["published", "ambiguous", "verify_failed"].includes(release.status);
  return (
    <section className="rd-stack" aria-label="Release targets">
      <h2>Release targets</h2>
      {!targets.length && <p>No target status recorded.</p>}
      {targets.map((t) => (
        <Line key={t.platform} label={t.platform} state={t.status}>
          {t.error && <p className="rd-bad">{t.error}</p>}
        </Line>
      ))}
      {checks.length > 0 && <h3>Download checks</h3>}
      {checks.map((item, i) => {
        const passed =
          item.match &&
          item.sha512_match &&
          item.observed_version === item.expected_version &&
          !item.error;
        return (
          <Line
            key={i}
            label={item.platform + " · " + item.channel}
            state={passed ? "passed" : "failed"}
          >
            <p>
              Expected {item.expected_version} ·{" "}
              {item.observed_version
                ? "Found " + item.observed_version
                : "Version unavailable"}
            </p>
            <small>
              {item.sha512_match ? "SHA-512 matched" : "SHA-512 unconfirmed"} ·{" "}
              {at(item.checked_at)}
            </small>
            {item.error && <p className="rd-bad">{item.error}</p>}
          </Line>
        );
      })}
      {mayVerify && (
        <div className="rd-stack">
          <small>
            Check the published version and file on every target. Nashira saves
            the results and flags mismatches.
          </small>
          <button className="b" disabled={disabled} onClick={verify}>
            Check downloads
          </button>
        </div>
      )}
    </section>
  );
}

export function Receipts({ release }: { release: Release }) {
  const {
    publication_receipts: publish = [],
    client_update_receipts: updates = [],
    recovery_receipts: actions = [],
  } = release;
  return (
    <section className="rd-stack" aria-label="Receipts">
      <h2>Receipts</h2>
      {!publish.length && !updates.length && !actions.length && (
        <p>No publication, client update or recovery receipts recorded.</p>
      )}
      {publish.map((r, i) => (
        <Line key={i} label={r.target_id + " · Publication"} state={r.outcome}>
          <small>
            {r.producer} · {at(r.observed_at)}
          </small>
          <details>
            <summary>Publication receipt</summary>
            <Facts
              copy
              values={{
                Object: r.destination_object,
                Receipt: r.external_receipt,
                Digest: r.artifact_digest,
                Candidate: r.candidate_id,
                Destination: r.destination_revision_id,
              }}
            />
          </details>
        </Line>
      ))}
      {updates.map((r, i) => (
        <Line
          key={i}
          label={r.target_id + " · Client update"}
          state={r.windows ? "reported" : r.outcome}
        >
          <small>
            {r.producer} · {at(r.observed_at)}
          </small>
          <details>
            <summary>Client receipt</summary>
            <Facts
              copy
              values={{
                ...(r.windows
                  ? {
                      "Previous version": r.windows.from_version,
                      "Previous executable": r.predecessor_ref,
                      "Installer SHA-256": r.successor_digest,
                      "Download SHA-512": r.windows.download,
                      "Installer bytes": r.windows.installer_bytes,
                      "Installed payload": r.windows.payload,
                      "Installed executable": r.windows.executable,
                      Uninstaller: r.windows.uninstaller,
                      "Installed files": r.windows.files,
                      "Installed bytes": r.windows.bytes,
                      "Saved work":
                        r.windows.saved_task &&
                        r.windows.saved_task === r.windows.reopened_task
                          ? "Client reported the same work after reopening"
                          : "Restoration unconfirmed",
                    }
                  : {
                      Predecessor: r.predecessor_ref,
                      Successor: r.successor_digest,
                    }),
                Version: r.verified_version,
                Receipt: r.external_receipt,
                Candidate: r.candidate_id,
              }}
            />
          </details>
        </Line>
      ))}
      {actions.map((r, i) => (
        <Line
          key={i}
          label={
            words(r.action) + (r.dry_run ? " · Preview only" : " · Recovery")
          }
          state={r.dry_run ? "not executed" : r.outcome}
        >
          <small>
            {words(r.health)} · {at(r.observed_at)}
          </small>
          <details>
            <summary>
              {r.dry_run ? "Preview details" : "Recovery receipt"}
            </summary>
            <Facts
              copy
              values={{
                Deployment: r.deployment_id,
                ...(r.dry_run
                  ? { Preview: r.preview_ref }
                  : { Receipt: r.external_receipt }),
                Candidate: r.candidate_id,
                Destination: r.destination_revision_id,
                ...(r.release_digest && { "Release digest": r.release_digest }),
                ...(r.bundle_sha256 && { Bundle: r.bundle_sha256 }),
              }}
            />
          </details>
        </Line>
      ))}
    </section>
  );
}

export function Evidence({ release: r }: { release: Release }) {
  const { candidate: c, destination_revision: d, review_binding: review } = r;
  const owners = c?.capability_declaration;
  return (
    <section className="rd-evidence" aria-label="Build and review records">
      <h2>Build and review records</h2>
      <details>
        <summary>Release identity</summary>
        <Facts
          values={{
            Created: at(r.created_at),
            Updated: at(r.updated_at),
            ...(r.published_at && { Published: at(r.published_at) }),
            ...(r.released_by && { "Released by": r.released_by }),
          }}
        />
        <Facts
          copy
          values={{
            "Release ID": r.id,
            "Profile ID": r.profile_id,
            "Owner deployment": r.deployment_id,
            "Candidate ID": r.candidate_id ?? c?.candidate_id,
            "Destination revision":
              r.destination_revision_id ?? d?.destination_revision_id,
            "Review binding": review?.review_id ?? r.readiness_review_key,
            "Artifact manifest": r.artifact_digest,
            Source: c?.source_revision ?? r.git_commit_hash,
            Channel: d?.channel ?? r.channel,
            "Authorization epoch":
              review?.authorization_epoch ?? r.authorization_epoch,
          }}
        />
      </details>
      <details>
        <summary>Destination and review</summary>
        <Facts
          copy
          values={{
            "Destination kind": d?.kind,
            Destination: d?.destination_id,
            "Review channel": review?.channel ?? r.channel,
            Targets:
              review?.targets?.join(", ") ||
              r.platforms?.map((t) => t.platform).join(", "),
            "Evidence digest": review?.evidence_set_digest,
            "Configuration digest": d?.configuration_digest,
          }}
        />
      </details>
      <details>
        <summary>Candidate evidence</summary>
        {!c ? (
          <p>No candidate identity is available for review.</p>
        ) : (
          <>
            <Facts
              copy
              values={{
                "Profile revision": c.profile_revision,
                "Dependency lock": c.dependency_lock_digest,
                "Policy digest": c.policy_digest,
              }}
            />
            <h3>Operational ownership</h3>
            <Facts
              values={{
                Support: owners?.support_owner,
                Incident: owners?.incident_owner,
                "Customer contact": owners?.customer_contact,
                Release: owners?.release_authority,
                Rollback: owners?.rollback_authority,
                "Degraded mode": owners?.degraded_mode_authority,
              }}
            />
            <h3>Artifacts · {c.artifacts?.length ?? 0}</h3>
            {c.artifacts?.map((a) => (
              <div className="rd-line" key={a.target.id}>
                <strong>{a.target.id}</strong>
                <p>
                  {a.target.os} · {a.target.architecture} · {a.target.format} ·{" "}
                  {Number.parseInt(
                    String(a.size_bytes || 0),
                    10,
                  ).toLocaleString()}{" "}
                  bytes
                </p>
                <Facts
                  copy
                  values={{
                    Digest: a.digest,
                    "Immutable reference": a.immutable_ref,
                    Signer: a.signer_ref,
                    Signature: a.signature_digest,
                  }}
                />
              </div>
            ))}
          </>
        )}
      </details>
    </section>
  );
}
