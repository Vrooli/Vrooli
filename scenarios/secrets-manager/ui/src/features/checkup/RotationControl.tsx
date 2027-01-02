import { useState, useEffect } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { rotatePassword, type Rotation, type VaultItem } from "../../lib/passwordManagerApi";
import { useConfirmation } from "../asking/confirmationContext";

export function RotationControl({ item, onFinish }: { item: VaultItem; onFinish: () => void }) {
  const [state, setState] = useState<Rotation>();
  const [error, setError] = useState("");
  const [code, setCode] = useState("");
  const [busy, setBusy] = useState(false);
  const confirm = useConfirmation();
  useEffect(() => {
    let active = true;
    void rotatePassword(item.id)
      .then((next) => {
        if (active) setState(next);
      })
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, [item.id]);
  if (!state?.available) return null;
  const change = async (action: "stage" | "verify" | "cancel") => {
    setBusy(true);
    setError("");
    try {
      const passphrase = await confirm(
        action === "cancel" ? "Cancel password change" : "Change password at " + item.name,
      );
      const next = await rotatePassword(item.id, {
        revision: state.revision || item.revision,
        action,
        code: action !== "stage" && code ? code : undefined,
        passphrase,
      });
      setState(next);
      setCode("");
      if (next.status === "verified") onFinish();
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : "Couldn’t check the new password.");
    } finally {
      setBusy(false);
    }
  };
  return (
    <section className="panel-card">
      <h3>Change the password</h3>
      <p>Keep the old password until the new one works at {item.uri}.</p>
      {error && <p role="alert">{error}</p>}
      {["staged", "needs_code", "unconfirmed"].includes(state.status) ? (
        <>
          {state.status === "unconfirmed" && (
            <p>It’s unclear which password the site accepted. Check again.</p>
          )}
          {["needs_code", "unconfirmed"].includes(state.status) && (
            <label>
              Code from the site{state.status === "unconfirmed" ? " (optional)" : ""}
              <Input autoComplete="one-time-code" value={code} onChange={(e) => setCode(e.target.value)} />
            </label>
          )}
          <Button className="button-primary" disabled={busy} onClick={() => void change("verify")}>
            Check sign-in
          </Button>
          <Button disabled={busy} onClick={() => void change("cancel")}>
            Cancel change
          </Button>
        </>
      ) : (
        <Button disabled={busy} onClick={() => void change("stage")}>
          Start a password change
        </Button>
      )}
    </section>
  );
}
