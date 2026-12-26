import { useEffect, useState, type ReactNode } from "react";
import { Eye, EyeOff, LockKeyhole, Orbit } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Input } from "@vrooli/react-component-library/Input/1";
import { getSharedItems, type SharedItem } from "../../lib/passwordManagerApi";
import "./vaultEntry.css";

type Step = "create" | "unlock" | "key" | "offline" | "external";

export function VaultPassword({
  create = false,
  onSubmit,
  onSkip,
  needsPassword = true,
  submitLabel,
}: {
  create?: boolean;
  onSubmit: (password: string) => Promise<void>;
  onSkip?: () => Promise<void>;
  needsPassword?: boolean;
  submitLabel?: string;
}) {
  const [password, setPassword] = useState("");
  const [visible, setVisible] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  async function submit(skip = false) {
    if (busy) return;
    if (!skip && create) {
      const utf8 = new TextEncoder();
      if (utf8.encode(password.trim()).length < 12 || utf8.encode(password).length > 72) {
        setError("Use 12 to 72 bytes. Spaces at either end don’t count toward the minimum.");
        return;
      }
    }
    setVisible(false);
    setError("");
    setPassword("");
    setBusy(true);
    try {
      if (skip && onSkip) await onSkip();
      else await onSubmit(password);
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : "Couldn’t open your vault. Please try again.");
    } finally {
      setBusy(false);
    }
  }
  return (
    <form
      className="vault-password"
      onSubmit={(event) => {
        event.preventDefault();
        void submit();
      }}
    >
      {needsPassword && (
        <>
          <label htmlFor="vault-password">{create ? "New vault password" : "Vault password"}</label>
          <div className="password-control">
            <Input
              id="vault-password"
              value={password}
              onChange={(event) => setPassword(event.currentTarget.value)}
              required
              disabled={busy}
              type={visible ? "text" : "password"}
              autoComplete={create ? "new-password" : "current-password"}
              aria-describedby={create ? "password-guidance" : undefined}
            />
            <Button
              type="button"
              aria-label={visible ? "Hide password" : "Show password"}
              onClick={() => setVisible(!visible)}
            >
              {visible ? <EyeOff size={20} /> : <Eye size={20} />}
            </Button>
          </div>
          {create && <p id="password-guidance">Use at least 12 characters.</p>}
        </>
      )}
      {error && <p role="alert">{error}</p>}
      <Button
        type="submit"
        className="button-primary"
        disabled={busy}
        data-testid={create ? "vault-set-password" : "vault-unlock"}
      >
        {busy ? "Please wait…" : (submitLabel ?? (create ? "Set password" : "Unlock"))}
      </Button>
      {onSkip && (
        <Button type="button" disabled={busy} onClick={() => void submit(true)}>
          Skip for now
        </Button>
      )}
    </form>
  );
}

export function VaultEntry({
  step,
  needsPassword,
  submit,
  skip,
  retry,
  login,
  token,
  children,
}: {
  step: Step;
  needsPassword: boolean;
  submit: (password: string) => Promise<void>;
  skip: () => Promise<void>;
  retry: () => Promise<void>;
  login?: () => void;
  token?: () => void;
  children?: ReactNode;
}) {
  const create = step === "create";
  const title = {
    create: "Protect your vault",
    unlock: "Unlock your vault",
    offline: "Can’t reach your vault",
    key: "Your vault key is missing",
    external: "Sign in to your vault",
  }[step];
  return (
    <section className="locked vault-entry" aria-label="Vault access">
      <div className="entry-intro">
        <span className="entry-symbol">{create ? <Orbit size={34} /> : <LockKeyhole size={32} />}</span>
        <h1>{title}</h1>
        {create && (
          <p>
            Use a password for sensitive actions like showing a saved password. You can also add one later in
            Settings.
          </p>
        )}
      </div>
      <div className="entry-panel">
        {create || step === "unlock" ? (
          <VaultPassword
            create={create}
            onSubmit={submit}
            onSkip={create ? skip : undefined}
            needsPassword={create || needsPassword}
          />
        ) : (
          <>
            {step === "key" && (
              <p>The original encryption key must be restored before your saved logins can open.</p>
            )}
            {step === "offline" && (
              <p>Check your connection. You can still take the tour without opening your vault.</p>
            )}
            {step === "external" && <SharedItems />}
            {step === "external" && (
              <p>
                {login
                  ? "Use your workspace account to continue."
                  : token
                    ? "Use your existing owner credentials."
                    : "Only the owner can open this vault. You can still take the tour."}
              </p>
            )}
            {login ? (
              <Button className="button-primary" onClick={login}>
                Sign in
              </Button>
            ) : (
              !token && (
                <Button className="button-primary" onClick={() => void retry()}>
                  Try again
                </Button>
              )
            )}
            {token && step === "external" && <Button onClick={token}>Sign in as owner</Button>}
            <Button onClick={() => void skip()}>Skip for now</Button>
          </>
        )}
        {children}
      </div>
    </section>
  );
}

function SharedItems() {
  const [items, setItems] = useState<SharedItem[]>([]);
  useEffect(() => {
    let active = true;
    void getSharedItems()
      .then((shared) => {
        if (active) setItems(shared);
      })
      .catch(() => {
        /* Public listings may be disabled. */
      });
    return () => {
      active = false;
    };
  }, []);
  if (!items.length) return null;
  return (
    <section aria-label="Available to every agent">
      <h2>Available to every agent</h2>
      <ul className="shared-items">
        {items.map((item) => (
          <li key={item.id}>
            {item.name}
            <small>{item.type}</small>
          </li>
        ))}
      </ul>
    </section>
  );
}
