import { EnvImport } from "../checkup/EnvImport";
import { useCallback, useEffect, useState } from "react";
import { SelectControl } from "../../components/ui/select-control";
import { Textarea as RclTextarea } from "@vrooli/react-component-library/Textarea/1";
import { Archive, Check, ShieldCheck } from "lucide-react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import {
  listVaultItems,
  commitVaultImport,
  getRecoveryStatus,
  previewVaultImport,
  type VaultItem,
} from "../../lib/passwordManagerApi";
import { itemLabels } from "../inventory/itemLabels";
import { ErrorBoundaryNotice } from "../../components/ui/ErrorBoundaryNotice";

export function RecoveryPage({
  onExport,
  onRestore,
  onChanged,
}: {
  onExport: (format: "native" | "plaintext") => void;
  onRestore: (id: string) => Promise<void>;
  onChanged: () => void;
}) {
  const [status, setStatus] = useState<Awaited<ReturnType<typeof getRecoveryStatus>> | null>(null);
  const [trash, setTrash] = useState<VaultItem[]>([]);
  const [bundle, setBundle] = useState("");
  const [policy, setPolicy] = useState<"skip" | "rename" | "replace">("skip");
  const [preview, setPreview] = useState<Awaited<ReturnType<typeof previewVaultImport>> | null>(null);
  const [message, setMessage] = useState("");
  const refresh = useCallback(async () => {
    try {
      const [recovery, items] = await Promise.all([getRecoveryStatus(), listVaultItems("", true)]);
      setStatus(recovery);
      setTrash((items.items || []).filter((item) => item.trashed));
      setMessage("");
    } catch (caught) {
      setMessage(caught instanceof Error ? caught.message : "Recovery status could not be loaded.");
    }
  }, []);
  useEffect(() => {
    void refresh();
  }, [refresh]);
  const inspectImport = async () => {
    try {
      setPreview(await previewVaultImport(bundle));
      setMessage("");
    } catch (caught) {
      setPreview(null);
      setMessage(caught instanceof Error ? caught.message : "Import preview failed.");
    }
  };
  const commitImport = async () => {
    try {
      const result = await commitVaultImport(bundle, policy);
      setMessage(`Imported ${result.created} item(s); skipped ${result.skipped}.`);
      setBundle("");
      setPreview(null);
      await refresh();
      onChanged();
    } catch (caught) {
      setMessage(caught instanceof Error ? caught.message : "Import failed.");
    }
  };
  const recoveryEvidence = status?.evidence || [];
  return (
    <section
      className="single-column"
      data-experience-region="recovery-workspace"
      data-experience-surface="recovery-workspace"
      data-experience-state="ready"
    >
      <div className="section-intro">
        <div>
          <span className="eyebrow">CONTINUITY</span>
          <h2>Recovery and bin</h2>
          <p className="muted">Check your backup and restore a saved copy.</p>
        </div>
      </div>
      {message && <ErrorBoundaryNotice message={message} />}
      <EnvImport onChanged={onChanged} />
      <div className="recovery-grid">
        <div className="panel-card">
          <span className={status?.key_available ? "status-chip online" : "status-chip"}>
            <ShieldCheck size={14} />
            {status?.key_available ? "Authority key available" : "Authority key unavailable"}
          </span>
          <h3>Your backup key</h3>
          <p>Keep the key safe. You need it to read an encrypted backup.</p>
          <p className="muted">
            Backup: {status?.backup_status || "checking"} · Restore: {status?.restore_status || "checking"}
          </p>
          <span className={status?.recovery_ready ? "status-chip online" : "status-chip"}>
            {status?.recovery_ready ? "Recovery evidence verified" : "Recovery drill still required"}
          </span>
          {status?.remediation && <p className="muted">{status.remediation}</p>}
          <RclButton className="button button-primary" onClick={() => onExport("native")}>
            Download encrypted export
          </RclButton>
        </div>
        <div className="panel-card">
          <span className="status-chip">Unencrypted file</span>
          <h3>Readable copy</h3>
          <p>Anyone who gets this file can read all your passwords.</p>
          <RclButton className="button button-danger" onClick={() => onExport("plaintext")}>
            Export plaintext
          </RclButton>
        </div>
      </div>
      {recoveryEvidence.length > 0 && (
        <div className="panel-card">
          <div className="panel-heading">
            <ShieldCheck size={18} />
            <div>
              <h3>Owner evidence</h3>
              <p>
                These receipts come from {status?.evidence_owner || "the backup owner"}; values and artifact
                contents are never shown here.
              </p>
            </div>
          </div>
          {recoveryEvidence.map((entry) => (
            <div className="request-row" key={`${entry.kind}:${entry.artifact_identity}`}>
              <strong>{entry.kind}</strong>
              <span>
                {entry.artifact_identity} · {entry.verified ? "verified" : "incomplete"}
              </span>
              {entry.checksum && (
                <small>Checksum present · observed {new Date(entry.observed_at).toLocaleString()}</small>
              )}
            </div>
          ))}
        </div>
      )}
      <div className="panel-card">
        <div className="panel-heading">
          <Archive size={18} />
          <div>
            <h3>Import an encrypted copy</h3>
            <p>Nothing is added until you confirm.</p>
          </div>
        </div>
        <label>
          Native export JSON
          <RclTextarea
            value={bundle}
            onChange={(event) => {
              setBundle(event.target.value);
              setPreview(null);
            }}
            rows={7}
            placeholder="Paste an encrypted native export"
          />
        </label>
        <div className="modal-footer">
          <span />
          <RclButton
            className="button button-quiet"
            disabled={!bundle.trim()}
            onClick={() => void inspectImport()}
          >
            Preview import
          </RclButton>
          <SelectControl
            value={policy}
            onChange={(event) => setPolicy(event.target.value as typeof policy)}
            aria-label="Duplicate policy"
          >
            <option value="skip">Skip duplicates</option>
            <option value="rename">Rename duplicates</option>
            <option value="replace">Replace duplicates</option>
          </SelectControl>
          <RclButton
            className="button button-primary"
            disabled={!preview}
            onClick={() => void commitImport()}
          >
            Commit import
          </RclButton>
        </div>
        {preview && (
          <div className="grant-summary">
            <Check size={15} />
            <span>
              {preview.item_count} item(s), {preview.duplicate_candidates.length} duplicate candidate(s),{" "}
              {preview.unsupported_items.length} unsupported item(s)
            </span>
          </div>
        )}
      </div>
      <div className="panel-card">
        <div className="panel-heading">
          <Archive size={18} />
          <div>
            <h3>Bin</h3>
            <p>Restore a login to use it again.</p>
          </div>
        </div>
        {trash.length === 0 ? (
          <span className="empty-label">The bin is empty</span>
        ) : (
          trash.map((item) => (
            <div className="request-row" key={item.id}>
              <strong>{item.name}</strong>
              <span>
                {itemLabels[item.type] || item.type} · revision {item.revision}
              </span>
              <RclButton
                className="button button-quiet"
                onClick={() => void onRestore(item.id).then(refresh)}
              >
                Restore
              </RclButton>
            </div>
          ))
        )}
      </div>
    </section>
  );
}
