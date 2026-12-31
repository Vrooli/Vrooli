import { useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { setProjectCredentialValue, type ProjectCredential } from "../../lib/passwordManagerApi";
import {
  credentialAttention,
  credentialConfigured,
  credentialNeedsAttention,
  credentialStateLabel,
} from "../../lib/credentialStatus";
import { useCredentialInventory } from "../../lib/useCredentialInventory";

// The operator-facing inventory of the host credential authority: the full set
// of project credentials, not just the personal vault. It reads the public
// discovery surface so it also works while the personal vault is locked. In
// open testing mode each configured row also carries its credential value, so
// the operator sees and manages everything here with no reveal ceremony. In
// strict mode the server sends metadata only and no value is shown.
//
// Rows that have a value come first, so the list leads with what is usable. A
// credential may carry an informational status flag ("rotation advised", for
// one); it is shown only — nothing here rotates, purges or deletes anything.
export function ProjectKeyInventory() {
  const { rows: loaded, loading, failed, reload } = useCredentialInventory();
  const [editing, setEditing] = useState<string>();
  const [draft, setDraft] = useState("");
  const [saving, setSaving] = useState(false);
  const [saveError, setSaveError] = useState<string>();

  const rows = loaded
    ? [...loaded].sort(
        (a, b) => Number(credentialConfigured(b)) - Number(credentialConfigured(a)),
      )
    : undefined;
  const configured = rows?.filter(credentialConfigured).length ?? 0;
  const missing = (rows?.length ?? 0) - configured;
  const attention = rows?.filter(credentialNeedsAttention).length ?? 0;

  async function save(row: ProjectCredential) {
    setSaving(true);
    setSaveError(undefined);
    try {
      await setProjectCredentialValue(row.identity, row.field, draft);
      setEditing(undefined);
      setDraft("");
      await reload();
    } catch {
      setSaveError("Couldn’t save that key. Try again.");
    } finally {
      setSaving(false);
    }
  }

  return (
    <section aria-label="Project keys" className="panel" data-testid="project-keys">
      <div className="panel-heading">
        <h2>Project credentials</h2>
      </div>
      <p className="muted">
        Credentials declared by this Vrooli project, held by this computer. Your
        own logins live in your personal vault; these are the project’s keys.
        Change any value here and it is written straight to the key store on
        this computer.
      </p>
      {failed ? (
        <p role="alert">
          Couldn’t check project credentials.{" "}
          <Button className="button button-quiet" disabled={loading} onClick={() => void reload()}>
            Retry
          </Button>
        </p>
      ) : (
        <div aria-live="polite">
          {rows ? (
            <>
              <p data-testid="project-keys-summary">
                {rows.length === 0
                  ? "This project declares no credentials."
                  : `Your project credentials (${configured})`}
                {rows.length > 0 && missing > 0 && ` · ${missing} not set`}
                {attention > 0 && ` · ${attention} need attention`}
              </p>
              {saveError && <p role="alert">{saveError}</p>}
              <ul className="project-keys-list" data-testid="project-keys-list">
                {rows.map((row) => {
                  const key = `${row.identity}:${row.field}`;
                  const isEditing = editing === key;
                  return (
                    <li className="setting-row" key={key}>
                      <div style={{ overflowWrap: "anywhere" }}>
                        <strong>{row.label || row.field}</strong>
                        <p>
                          {row.identity} · {row.field} ·{" "}
                          {row.required ? "Required" : "Optional"}
                        </p>
                        {row.provider && <p className="muted">{row.provider}</p>}
                        {credentialNeedsAttention(row) && (
                          <p
                            className="attention-note"
                            data-testid="project-key-attention"
                            data-attention={row.attention}
                          >
                            Needs attention · {credentialAttention(row)} · nothing is changed
                            automatically
                          </p>
                        )}
                        {isEditing ? (
                          <div className="project-key-edit">
                            <input
                              aria-label={`New value for ${row.label || row.field}`}
                              data-testid="project-key-value-input"
                              type="text"
                              value={draft}
                              onChange={(event) => setDraft(event.target.value)}
                            />
                            <Button
                              className="button button-primary"
                              disabled={saving}
                              onClick={() => void save(row)}
                            >
                              {saving ? "Saving…" : "Save"}
                            </Button>
                            <Button
                              className="button button-quiet"
                              disabled={saving}
                              onClick={() => {
                                setEditing(undefined);
                                setDraft("");
                              }}
                            >
                              Cancel
                            </Button>
                          </div>
                        ) : (
                          <p className="project-key-value">
                            <code data-testid="project-key-value">
                              {row.value ? row.value : "— not set —"}
                            </code>{" "}
                            <Button
                              className="button button-quiet"
                              onClick={() => {
                                setEditing(key);
                                setDraft(row.value ?? "");
                              }}
                            >
                              {row.value ? "Change" : "Set value"}
                            </Button>
                          </p>
                        )}
                      </div>
                      <span
                        className={
                          credentialConfigured(row) ? "status-chip online" : "status-chip"
                        }
                      >
                        {credentialStateLabel(row)}
                      </span>
                    </li>
                  );
                })}
              </ul>
              <Button className="button button-quiet" disabled={loading} onClick={() => void reload()}>
                {loading ? "Checking…" : "Check again"}
              </Button>
            </>
          ) : (
            <p className="muted">{loading ? "Checking project credentials…" : "No key status yet."}</p>
          )}
        </div>
      )}
    </section>
  );
}
