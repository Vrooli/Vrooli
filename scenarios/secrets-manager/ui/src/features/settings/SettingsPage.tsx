import { VaultPassword } from "../setup/VaultEntry";
import type { ReactNode } from "react";
import { Devices } from "../setup/Devices";
import { useEffect, useState } from "react";
import { Settings } from "lucide-react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { type PassersState } from "../passers/usePassers";
import {
  getAuthorizationSettings,
  hasPersonalSession,
  setAuthorizationMode,
  type AuthorizationMode,
  type AuthorizationSettings,
} from "../../lib/passwordManagerApi";
import { privateService } from "../../lib/product";

export function SettingsPage({
  replayTour,
  passkeys,
  onSetPassword,
  onLogin,
  onToken,
  passers,
  open,
  onMode,
  plain,
  onToggle,
}: {
  open: (page: string) => void;
  onMode: (mode: AuthorizationMode) => void;
  plain: boolean;
  onToggle: () => void;
  replayTour?: () => void;
  passkeys?: ReactNode;
  onSetPassword?: (password: string) => Promise<void>;
  onLogin: () => void;
  onToken: () => void;
  passers: PassersState;
}) {
  const [authorization, setAuthorization] = useState<AuthorizationSettings | null>(null);
  const [authorizationError, setAuthorizationError] = useState("");
  const [authorizationBusy, setAuthorizationBusy] = useState(false);
  useEffect(() => {
    let active = true;
    // Reading the dial needs a signed-in owner; stay quiet when it is not yet
    // available instead of showing an error on the settings page.
    void getAuthorizationSettings()
      .then((settings) => {
        if (active) setAuthorization(settings);
      })
      .catch(() => undefined);
    return () => {
      active = false;
    };
  }, []);
  const changeMode = async (mode: AuthorizationMode) => {
    setAuthorizationBusy(true);
    setAuthorizationError("");
    try {
      const updated = await setAuthorizationMode(mode);
      setAuthorization(updated);
      onMode(updated.mode);
    } catch (caught) {
      setAuthorizationError(
        caught instanceof Error ? caught.message : "Could not change the authorization mode.",
      );
    } finally {
      setAuthorizationBusy(false);
    }
  };
  const mode = authorization?.mode;
  return (
    <section
      className="single-column"
      data-experience-region="settings-workspace"
      data-experience-surface="settings-workspace"
      data-experience-state="static"
    >
      <h1>Settings</h1>
      {onSetPassword && (
        <section className="panel-card">
          <h2>Protect your vault</h2>
          <VaultPassword create onSubmit={onSetPassword} />
        </section>
      )}
      {replayTour && <RclButton onClick={replayTour}>Replay walkthrough</RclButton>}
      <div className="panel-card settings-list">
        {(!hasPersonalSession() || authorization?.open_mode_available || mode === "open") && (
          <div data-testid="authorization-mode">
            <div>
              <h3>Who can get in</h3>
              <p>
                <strong>Strict</strong> checks identity and permissions. <strong>Open</strong> lets anyone
                read or change everything without checking identity or permissions. Use only for testing.
              </p>
              {authorizationError && (
                <p className="inline-warning" role="alert">
                  {authorizationError}
                </p>
              )}
            </div>
            <div className="inline-actions">
              <RclButton
                data-testid="authorization-strict"
                className="button button-quiet"
                disabled={authorizationBusy || mode === "strict"}
                onClick={() => void changeMode("strict")}
              >
                Strict{mode === "strict" ? " (in force)" : ""}
              </RclButton>
              <RclButton
                data-testid="authorization-open"
                className="button button-danger"
                disabled={
                  authorizationBusy ||
                  (authorization !== null && !authorization.open_mode_available) ||
                  mode === "open"
                }
                onClick={() => void changeMode("open")}
              >
                Open (testing){mode === "open" ? " (in force)" : ""}
              </RclButton>
            </div>
          </div>
        )}
        {privateService && passkeys}
        {privateService && <Devices />}
        {!privateService && !hasPersonalSession() && !onSetPassword && (
          <div>
            <h3>Your way in</h3>
            <div className="inline-actions">
              <RclButton onClick={onLogin}>Sign in</RclButton>
              <RclButton onClick={onToken}>Connect browser</RclButton>
            </div>
          </div>
        )}
        <RclButton onClick={() => open("access")}>Access</RclButton>
        <RclButton onClick={() => open("recovery")}>Recovery</RclButton>
        <RclButton onClick={() => open("sources")}>Sources</RclButton>
        <RclButton onClick={() => open("activity")}>View history</RclButton>
        <div data-testid="how-it-looks">
          <div>
            <h3>How it looks</h3>
            <RclButton onClick={onToggle}>{plain ? "Show planets" : "Use plain picture"}</RclButton>
            <p>
              Passers-by drift past now and then — plain things that never look like an agent, a door or a
              saucer and never wear a colour that means something. They stay away when your device asks for
              less movement.
            </p>
            <p className="muted" data-testid="passers-seen">
              {passers.seen.length} of 10 met
            </p>
          </div>
          <div className="inline-actions">
            <RclButton
              data-testid="passers-toggle"
              className={passers.enabled ? "button button-quiet" : "button button-primary"}
              onClick={() => passers.setEnabled(!passers.enabled)}
            >
              {passers.enabled ? "Turn passers-by off" : "Turn passers-by on"}
            </RclButton>
          </div>
        </div>
      </div>
    </section>
  );
}
