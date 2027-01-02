import { useState } from "react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Dialog as RclDialog } from "@vrooli/react-component-library/Dialog/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { PasswordInput as RclPasswordInput } from "@vrooli/react-component-library/PasswordInput/2";
import { loginWithAuthenticator } from "../../lib/passwordManagerApi";
import { ErrorBoundaryNotice } from "../../components/ui/ErrorBoundaryNotice";

export function LoginModal({ onClose, onConnected }: { onClose: () => void; onConnected: () => void }) {
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async () => {
    setBusy(true);
    setError("");
    try {
      await loginWithAuthenticator(email, password);
      onConnected();
    } catch (caught) {
      setError(caught instanceof Error ? caught.message : "Sign in failed.");
    } finally {
      setBusy(false);
    }
  };
  return (
    <RclDialog
      open
      title="Sign in"
      description="Use your workspace account."
      closeLabel="Close"
      onClose={onClose}
      panelClassName="modal-card narrow"
    >
      <form
        onSubmit={(event) => {
          event.preventDefault();
          void submit();
        }}
      >
        {error && <ErrorBoundaryNotice message={error} />}
        <label>
          Email
          <RclInput
            required
            type="email"
            value={email}
            onChange={(event) => setEmail(event.target.value)}
            autoFocus
            autoComplete="username"
          />
        </label>
        <RclPasswordInput
          label="Password"
          required
          value={password}
          onValueChange={setPassword}
          autoComplete="current-password"
        />
        <div className="modal-footer">
          <span />
          <RclButton type="button" className="button button-quiet" onClick={onClose}>
            Cancel
          </RclButton>
          <RclButton type="submit" className="button button-primary" disabled={busy}>
            {busy ? "Signing in…" : "Sign in"}
          </RclButton>
        </div>
      </form>
    </RclDialog>
  );
}
export function TokenModal({
  value,
  onChange,
  onSubmit,
  onClose,
}: {
  value: string;
  onChange: (value: string) => void;
  onSubmit: () => void;
  onClose: () => void;
}) {
  return (
    <RclDialog
      open
      title="Connect this browser"
      description="This connection lasts for this session."
      closeLabel="Close"
      onClose={onClose}
      panelClassName="modal-card narrow"
    >
      <form
        onSubmit={(event) => {
          event.preventDefault();
          onSubmit();
        }}
      >
        <RclPasswordInput
          label="Owner access code"
          required
          value={value}
          onValueChange={onChange}
          autoFocus
          autoComplete="current-password"
          revealable={false}
        />
        <div className="modal-footer">
          <span />
          <RclButton type="button" className="button button-quiet" onClick={onClose}>
            Cancel
          </RclButton>
          <RclButton type="submit" className="button button-primary">
            Connect
          </RclButton>
        </div>
      </form>
    </RclDialog>
  );
}
