import { useEffect, useRef, useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import {
  approveWithPasskey,
  enrollPasskey,
  listPasskeys,
  removePasskey,
  unlockWithPasskey,
  type OwnerPasskey,
} from "../../lib/passwordManagerApi";
import { useConfirmation, type ApprovalBinding } from "../asking/confirmationContext";

function supported() {
  return (
    window.isSecureContext &&
    !!navigator.credentials &&
    typeof PublicKeyCredential !== "undefined" &&
    typeof PublicKeyCredential.parseCreationOptionsFromJSON === "function" &&
    typeof PublicKeyCredential.parseRequestOptionsFromJSON === "function" &&
    typeof PublicKeyCredential.prototype.toJSON === "function"
  );
}

function usePasskeyAction() {
  const current = useRef<AbortController | null>(null);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  useEffect(() => () => current.current?.abort(), []);
  async function run(operation: (signal: AbortSignal) => Promise<string>, fallback: string) {
    if (current.current) return;
    const controller = new AbortController();
    current.current = controller;
    setMessage("");
    setBusy(true);
    try {
      const result = await operation(controller.signal);
      if (!controller.signal.aborted) setMessage(result);
    } catch (error) {
      if (!controller.signal.aborted) {
        setMessage(
          (error instanceof Error || error instanceof DOMException) &&
            (error.name === "NotAllowedError" || error.message === "Cancelled.")
            ? "Passkey request canceled or timed out."
            : fallback,
        );
      }
    } finally {
      current.current = null;
      setBusy(false);
    }
  }
  return { busy, message, run };
}

export function PasskeyUnlock({ onUnlocked }: { onUnlocked: () => Promise<void> }) {
  const { busy, message, run } = usePasskeyAction();
  if (!supported()) return null;
  function unlock() {
    void run(async (signal) => {
      await unlockWithPasskey(signal);
      await onUnlocked();
      return "";
    }, "Couldn’t unlock here. Use your passphrase or try another passkey.");
  }
  return (
    <>
      <Button type="button" disabled={busy} onClick={unlock}>
        Unlock with passkey
      </Button>
      <span role="status">{message}</span>
    </>
  );
}

export function PasskeyApproval({
  binding,
  onBusy,
  onApproved,
}: {
  binding: ApprovalBinding;
  onBusy: (busy: boolean) => void;
  onApproved: (token: string) => void;
}) {
  const { busy, message, run } = usePasskeyAction();
  const [enrolled, setEnrolled] = useState(false);
  useEffect(() => {
    if (!supported()) return;
    const controller = new AbortController();
    void listPasskeys(controller.signal)
      .then(({ passkeys }) => {
        if (!controller.signal.aborted) setEnrolled(passkeys.length > 0);
      })
      .catch(() => setEnrolled(false));
    return () => controller.abort();
  }, []);
  if (!enrolled) return null;
  function approve() {
    void run(async (signal) => {
      onBusy(true);
      try {
        const token = await approveWithPasskey(binding.operation, binding.digest, signal);
        if (!signal.aborted) onApproved(token);
        return "";
      } finally {
        if (!signal.aborted) onBusy(false);
      }
    }, "Couldn’t confirm with this passkey. Try again or use your passphrase.");
  }
  return (
    <>
      <Button type="button" disabled={busy} onClick={approve}>
        Confirm with passkey
      </Button>
      <span role="status">{message}</span>
    </>
  );
}

export function ManagePasskeys({ onSignedOut }: { onSignedOut: () => void }) {
  const confirm = useConfirmation();
  const { busy, message, run } = usePasskeyAction();
  const [label, setLabel] = useState("This device");
  const [keys, setKeys] = useState<OwnerPasskey[]>([]);
  const [loadError, setLoadError] = useState(false);
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    void listPasskeys(controller.signal)
      .then(({ passkeys }) => {
        if (!controller.signal.aborted) {
          setKeys(passkeys ?? []);
          setLoadError(false);
        }
      })
      .catch(() => {
        if (!controller.signal.aborted) setLoadError(true);
      });
    return () => controller.abort();
  }, [revision]);

  function change(key?: OwnerPasskey) {
    void run(async (signal) => {
      const phrase = await confirm(
        key ? `Remove ${key.label} from this vault? This signs out devices using it.` : "Add a passkey?",
      );
      if (!phrase) throw new Error("Missing proof");
      if (key) {
        const result = await removePasskey(key.id, phrase, signal);
        if (result.signed_out) {
          onSignedOut();
          return "";
        }
      } else await enrollPasskey(label.trim(), phrase, signal);
      setRevision((r) => r + 1);
      return key ? "Passkey removed." : "Passkey added.";
    }, "Couldn’t update your passkeys. Check your passphrase and try again.");
  }

  return (
    <section aria-label="Passkeys" className="device-tools panel-card">
      <h3>Passkeys</h3>
      {supported() ? (
        <>
          <p>Unlock at this address with your device. Keep your passphrase for sensitive changes.</p>
          <label>
            Passkey name
            <Input
              disabled={busy}
              value={label}
              maxLength={48}
              onChange={(event) => setLabel(event.target.value)}
            />
          </label>
          <Button type="button" disabled={busy || !label.trim()} onClick={() => change()}>
            Add passkey
          </Button>
        </>
      ) : (
        <p>This browser can’t add passkeys here. You can still use your passphrase.</p>
      )}
      {keys.map((key) => (
        <div key={key.id} className="device-row">
          <span>{key.label}</span>
          <Button
            type="button"
            aria-label={`Remove ${key.label}`}
            disabled={busy}
            onClick={() => change(key)}
          >
            Remove
          </Button>
        </div>
      ))}
      {loadError && (
        <p role="alert">
          Couldn’t load your passkeys.{" "}
          <Button type="button" onClick={() => setRevision((r) => r + 1)}>
            Retry
          </Button>
        </p>
      )}
      <span role="status">{message}</span>
    </section>
  );
}
