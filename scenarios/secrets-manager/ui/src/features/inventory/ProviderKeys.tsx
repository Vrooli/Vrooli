import { useEffect, useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import {
  providerKey,
  type KeyAction,
  type ProviderReceipt,
} from "../../lib/passwordManagerApi";
import { useConfirmation } from "../asking/confirmationContext";

export function ProviderKeys({
  id,
  onFinish,
}: {
  id: string;
  onFinish: () => void;
}) {
  const [receipt, setReceipt] = useState<ProviderReceipt>();
  const [choice, setChoice] = useState<KeyAction>();
  const [busy, setBusy] = useState(false);
  const [completedHere, setCompletedHere] = useState(false);
  const [failed, setFailed] = useState(false);
  const confirm = useConfirmation();

  useEffect(() => {
    let active = true;
    void providerKey(id)
      .then((next) => {
        if (active) setReceipt(next);
      })
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, [id]);
  if (!receipt?.available) return null;

  const done =
    completedHere &&
    (receipt.status === "replaced" || receipt.status === "issued");
  const pending = receipt.status === "pending";
  const action = pending ? receipt.action : choice;

  async function change(operation: KeyAction, revision: number) {
    setBusy(true);
    setFailed(false);
    try {
      const passphrase = await confirm(
        operation === "replace" ? "Replace this key" : "Make a look-only key",
      );
      const result = await providerKey(id, {
        action: operation,
        revision,
        passphrase,
      });
      setReceipt(result);
      setCompletedHere(true);
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  }

  return (
    <section className="panel-card" aria-label="Provider keys">
      <h3>
        {receipt.account} · {receipt.origin}
      </h3>
      {done ? (
        <>
          <p role="status">
            {receipt.status === "issued"
              ? "Look-only key saved. Choose who can use it in Passwords."
              : "New key in place. Check dependent apps, then retire the old key at the provider."}
          </p>
          <Button onClick={onFinish}>Back to passwords</Button>
        </>
      ) : action ? (
        <div>
          {pending && (
            <p role="status">
              Waiting for verification. Resume this request to check again.
            </p>
          )}
          <p>
            {action === "replace"
              ? "Save the replacement here after verification. Apps using the old key may need updating."
              : "Save a separate key after the provider confirms read-only access. Your original key stays unchanged."}
          </p>
          <Button
            disabled={busy}
            onClick={() => void change(action, receipt.revision)}
          >
            {pending ? "Resume" : "Start"}
          </Button>
          {!pending && (
            <Button
              disabled={busy}
              onClick={() => {
                setChoice(undefined);
                setFailed(false);
              }}
            >
              Cancel
            </Button>
          )}
          {failed && (
            <p role="alert">
              Couldn’t confirm the change. Check the provider before retrying.
            </p>
          )}
        </div>
      ) : (
        <div className="inline-actions">
          <Button onClick={() => setChoice("read_only")}>
            Make a look-only key
          </Button>
          <Button onClick={() => setChoice("replace")}>Replace the key</Button>
        </div>
      )}
    </section>
  );
}
