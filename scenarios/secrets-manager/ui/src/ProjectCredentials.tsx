import { useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import {
  listProjectCredentials,
  type ProjectCredential,
} from "./lib/passwordManagerApi";

const stateLabel = {
  configured: "Configured",
  missing: "Not set",
  unavailable: "Couldn’t check",
};

export function ProjectCredentials() {
  const [rows, setRows] = useState<ProjectCredential[]>();
  const [loading, setLoading] = useState(false);
  const [failed, setFailed] = useState(false);

  async function refresh() {
    setLoading(true);
    setFailed(false);
    setRows(undefined);
    try {
      const { credentials } = await listProjectCredentials();
      setRows(credentials);
    } catch {
      setFailed(true);
    } finally {
      setLoading(false);
    }
  }

  return (
    <section aria-label="Project keys" className="panel">
      <h3>Project keys</h3>
      <p>
        Check the keys declared by this Vrooli project. Values stay in the key
        store on this computer.
      </p>
      <Button
        className="button button-quiet"
        disabled={loading}
        onClick={() => void refresh()}
      >
        {loading
          ? "Checking…"
          : rows || failed
            ? "Check again"
            : "Check project keys"}
      </Button>
      {failed && (
        <p role="alert">
          Couldn’t check project keys. Unlock and check the key store on this
          computer.
        </p>
      )}
      {rows && (
        <div aria-live="polite">
          <p>
            {rows.length === 0
              ? "This project declares no keys."
              : `${rows.filter((row) => row.state === "configured").length} of ${rows.length} configured`}
          </p>
          {rows.map((row) => (
            <div
              className="setting-row"
              key={JSON.stringify([row.identity, row.field])}
            >
              <div style={{ overflowWrap: "anywhere" }}>
                <strong>{row.label || row.field}</strong>
                <p>
                  {row.identity} · {row.field} ·{" "}
                  {row.required ? "Required" : "Optional"}
                </p>
                {!!row.consumers?.length && (
                  <p>Declared for {row.consumers.join(", ")}</p>
                )}
              </div>
              <span>{stateLabel[row.state]}</span>
            </div>
          ))}
        </div>
      )}
    </section>
  );
}
