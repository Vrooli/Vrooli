import { useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { importEnv, type EnvPreview } from "../../lib/passwordManagerApi";
import { useConfirmation } from "../asking/confirmationContext";

export function EnvImport({ onChanged }: { onChanged: () => void }) {
  const confirm = useConfirmation();
  const [file, setFile] = useState<File>();
  const [preview, setPreview] = useState<EnvPreview>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const inspect = async (commit = false) => {
    if (!file) return;
    setError("");
    setBusy(true);
    try {
      const source = await file.text();
      const passphrase = commit ? await confirm("Keep these keys") : undefined;
      const result = await importEnv(source, passphrase);
      setPreview(result);
      if (result.committed) {
        setFile(undefined);
        onChanged();
      }
    } catch (e) {
      setError(e instanceof Error ? e.message : "Couldn’t read that file.");
    } finally {
      setBusy(false);
    }
  };
  return (
    <section className="panel-card">
      <h3>A .env file</h3>
      <p>Each key gets its own door. The original file stays where it is.</p>
      <label>
        Choose a local file
        <input
          type="file"
          disabled={busy}
          onChange={(e) => {
            setFile(e.target.files?.[0]);
            setPreview(undefined);
            setError("");
          }}
        />
      </label>
      {error && <p role="alert">{error}</p>}
      {preview ? (
        <>
          <ul>
            {preview.items.map((item) => (
              <li key={item.name}>{item.name}</li>
            ))}
          </ul>
          {preview.committed ? (
            <p role="status">
              {preview.items.length} {preview.items.length === 1 ? "key" : "keys"} kept.
            </p>
          ) : (
            <Button disabled={busy} className="button-primary" onClick={() => void inspect(true)}>
              Keep these keys
            </Button>
          )}
        </>
      ) : (
        <Button disabled={!file || busy} onClick={() => void inspect()}>
          Preview names
        </Button>
      )}
    </section>
  );
}
