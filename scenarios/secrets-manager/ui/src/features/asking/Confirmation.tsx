import { VaultPassword } from "../setup/VaultEntry";
import {
  startPersonalVault,
  type PasswordChallenge,
  type registerPasswordPrompt,
} from "../../lib/passwordManagerApi";
import { useCallback, useEffect, useRef, useState, type ReactNode } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";

import { PasskeyApproval } from "../setup/Passkeys";
import {
  Approval,
  Confirmation,
  type ApprovalBinding,
  type Answer,
  type Confirm,
} from "./confirmationContext";

// Never cache an answer or carry a proof over to a different operation.
export function ConfirmationProvider({
  required,
  setupRequired,
  registerPrompt,
  onPasswordSet,
  children,
}: {
  required: boolean;
  setupRequired?: boolean;
  registerPrompt?: typeof registerPasswordPrompt;
  onPasswordSet?: () => void;
  children: ReactNode;
}) {
  const [challenge, setChallenge] = useState<PasswordChallenge>();
  const controller = useRef<AbortController>();
  const [action, setAction] = useState("");
  const [binding, setBinding] = useState<ApprovalBinding>();
  const [verifying, setVerifying] = useState(false);
  const reply = useRef<((value?: Answer) => void) | null>(null);
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => () => reply.current?.(), []);
  useEffect(() => {
    if (action) dialog.current?.showModal();
  }, [action]);
  const ask = useCallback(
    (title: string, approval?: ApprovalBinding, step?: PasswordChallenge): Promise<Answer> =>
      new Promise((resolve, reject) => {
        if (!step && !required && !setupRequired) return resolve({ phrase: "" });
        if (reply.current) return reject(new Error("Finish the other action first."));
        const trigger = document.activeElement;
        reply.current = (value) => {
          controller.current?.abort();
          controller.current = undefined;
          reply.current = null;
          setChallenge(undefined);
          dialog.current?.close?.();
          setAction("");
          setBinding(undefined);
          setVerifying(false);
          // Approval buttons are temporarily disabled until the decision settles.
          if (trigger instanceof HTMLElement)
            requestAnimationFrame(() => {
              if (trigger.isConnected && document.activeElement === document.body) trigger.focus();
            });
          if (value) resolve(value);
          else reject(new Error("Cancelled."));
        };
        setChallenge(step ?? (setupRequired ? "create" : undefined));
        setBinding(approval);
        setAction(title);
      }),
    [required, setupRequired],
  );
  useEffect(
    () =>
      registerPrompt?.(async (step) => {
        await ask(
          step === "create" ? "Set a password to continue" : "Confirm your vault password",
          undefined,
          step,
        );
      }),
    [ask, registerPrompt],
  );
  const confirm: Confirm = async (title) => {
    const answer = await ask(title);
    if (!("phrase" in answer)) throw new Error("Passphrase required.");
    return answer.phrase;
  };
  return (
    <Confirmation.Provider value={confirm}>
      <Approval.Provider value={ask}>{children}</Approval.Provider>
      {action && (
        <dialog className="pm-app proof" ref={dialog} aria-label={action} onCancel={() => reply.current?.()}>
          {challenge ? (
            <div className="modal-card">
              <h2>{action}</h2>
              {challenge === "create" && (
                <p>This action needs a vault password. Choose one now to continue.</p>
              )}
              <VaultPassword
                create={challenge === "create"}
                submitLabel={challenge === "create" ? "Set password and continue" : "Confirm"}
                onSubmit={async (phrase) => {
                  const request = new AbortController();
                  controller.current = request;
                  await startPersonalVault({ action: challenge, passphrase: phrase }, request.signal);
                  if (request.signal.aborted) return;
                  onPasswordSet?.();
                  reply.current?.({ phrase });
                }}
              />
              <Button type="button" onClick={() => reply.current?.()}>
                Cancel
              </Button>
            </div>
          ) : (
            <form
              className="modal-card"
              onSubmit={(event) => {
                event.preventDefault();
                if (verifying) return;
                const phrase = String(new FormData(event.currentTarget).get("phrase") || "");
                if (!phrase) return;
                reply.current?.({ phrase });
                event.currentTarget.reset();
              }}
            >
              <h2>{action}</h2>
              {binding && (
                <PasskeyApproval
                  binding={binding}
                  onBusy={setVerifying}
                  onApproved={(token) => reply.current?.({ token })}
                />
              )}
              <label>
                Your passphrase
                <Input
                  disabled={verifying}
                  autoFocus
                  name="phrase"
                  required
                  autoComplete="off"
                  type="password"
                />
              </label>
              <div className="inline-actions">
                <Button type="button" onClick={() => reply.current?.()}>
                  Cancel
                </Button>
                <Button disabled={verifying} className="button-primary" type="submit">
                  Confirm
                </Button>
              </div>
            </form>
          )}
        </dialog>
      )}
    </Confirmation.Provider>
  );
}
