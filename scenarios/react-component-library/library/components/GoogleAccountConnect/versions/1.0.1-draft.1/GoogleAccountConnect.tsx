/**
 * @libraryId react-component-library:GoogleAccountConnect
 * @displayName Google account connect
 * @description Guided Google OAuth browser-app connection flow: collect the Google client credentials, choose Gmail permissions, continue through Google consent, and choose the verified account to connect.
 * @version 1.0.1-draft.1
 * @tags ["google","gmail","accounts","oauth","onboarding"]
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { useEffect, useRef, useState, type FormEvent } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Checkbox } from "@vrooli/react-component-library/Checkbox/1";
import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { StyleSheet } from "@vrooli/react-component-library/StyleSheet/1";
import { useStrings } from "@vrooli/react-component-library/useLocale/1";

export interface GoogleAccountConnectStrings {
  title: string;
  subtitle: string;
  back: string;
  progressLabel: string;
  stepClient: string;
  stepAccess: string;
  stepAccount: string;
  loadingProfile: string;
  clientTitle: string;
  clientIntro: string;
  instructionsTitle: string;
  instructionsCredentials: string;
  openCredentials: string;
  instructionsConsent: string;
  instructionsGmailApi: string;
  enableGmailApi: string;
  instructionsClient: string;
  instructionsRedirect: string;
  agentHelp: string;
  agentPrompt: string;
  copyPrompt: string;
  copy: string;
  copied: string;
  copyFailed: string;
  instructionsPaste: string;
  savedTitle: string;
  savedHint: string;
  editClient: string;
  continueAccess: string;
  clientId: string;
  clientIdPlaceholder: string;
  clientSecret: string;
  clientSecretPlaceholder: string;
  clientSecretKeep: string;
  clientSecretHelp: string;
  clientIdRequired: string;
  clientSecretRequired: string;
  saveClient: string;
  savingClient: string;
  accessTitle: string;
  accessIntro: string;
  readTitle: string;
  readDetail: string;
  included: string;
  sendTitle: string;
  sendDetail: string;
  modifyTitle: string;
  modifyDetail: string;
  reauthorizeTitle: string;
  reauthorizeDetail: string;
  backClient: string;
  continueGoogle: string;
  startingGoogle: string;
  signInHint: string;
  accountTitle: string;
  accountIntro: string;
  checkingAccounts: string;
  checkAccounts: string;
  noAccounts: string;
  provisioning: string;
  permissions: string;
  useForMail: string;
  useForMailHint: string;
  connectAccount: string;
  connectingAccount: string;
  connectedTitle: string;
  connectedDetail: string;
  mailBound: string;
  mailNotBound: string;
  mailAccountId: string;
  connectAnother: string;
  done: string;
  tryAgain: string;
  startOver: string;
  returnCancelled: string;
  returnFailed: string;
  returnSignIn: string;
  requestError: string;
  scopeRead: string;
  scopeSend: string;
  scopeModify: string;
  scopeIdentity: string;
}

export const GOOGLE_ACCOUNT_CONNECT_STRINGS: GoogleAccountConnectStrings = {
  title: "Connect Gmail",
  subtitle:
    "Connect a Google account for Gmail. Google verifies the account; you choose it before anything is connected.",
  back: "Back to integrations",
  progressLabel: "Connection steps",
  stepClient: "Google app",
  stepAccess: "Access",
  stepAccount: "Account",
  loadingProfile: "Checking saved Google app setup…",
  clientTitle: "Set up your Google OAuth app",
  clientIntro:
    "Vrooli uses your own Google Cloud OAuth web client to request Gmail access. Use the same project throughout setup.",
  instructionsTitle: "Where to find the Client ID and Client secret",
  instructionsCredentials:
    "Open Google Cloud Console → APIs & Services → Credentials. Create or use an existing project.",
  openCredentials: "Open Google Cloud credentials",
  instructionsConsent:
    "In Google Auth Platform, complete Branding and Audience if needed. For personal Gmail, choose External. If publishing status is Testing, add the Gmail address you want to connect under Audience → Test users.",
  instructionsGmailApi: "Enable the Gmail API for the same project.",
  enableGmailApi: "Enable Gmail API",
  instructionsClient: "Create credentials → OAuth client ID → Web application.",
  instructionsRedirect: "Under Authorized redirect URIs, select Add URI and paste this exact value. Leave JavaScript origins alone.",
  agentHelp: "Get help from an AI assistant",
  copyPrompt: "Copy setup prompt",
  agentPrompt: "Walk me through connecting Gmail to Vrooli Mail one step at a time. Ask where I am first. Help me select a Google Cloud project, configure Google Auth Platform and test users if needed, enable Gmail API, and create a Web application OAuth client. Use this exact authorized redirect URI: {{uri}}. I will enter credentials privately in Vrooli, sign in and review consent myself. Never ask for secrets, tokens or authorization codes. Start with read access and explain optional send and modify permissions. Help me confirm the correct mailbox is connected without opening messages.",
  copy: "Copy",
  copied: "Copied",
  copyFailed: "Copy failed. Select the text and copy it manually.",
  instructionsPaste:
    "Paste the Client ID and Client secret below. The secret is stored in the encrypted credential vault and is never shown again.",
  savedTitle: "Google OAuth app saved",
  savedHint: "Client ID {{client}}. The client secret is stored securely.",
  editClient: "Edit Google app",
  continueAccess: "Continue to access",
  clientId: "Client ID",
  clientIdPlaceholder: "1234567890-abc.apps.googleusercontent.com",
  clientSecret: "Client secret",
  clientSecretPlaceholder: "Paste the client secret from Google Cloud",
  clientSecretKeep: "Leave blank to keep the saved secret",
  clientSecretHelp:
    "Write-only. Stored encrypted in Credential Authority and never displayed again.",
  clientIdRequired: "Enter the Google client ID.",
  clientSecretRequired: "Enter the Google client secret.",
  saveClient: "Save Google app",
  savingClient: "Saving…",
  accessTitle: "Choose Gmail access",
  accessIntro:
    "Read-only access is always included. Optional permissions can be added now; Vrooli Mail still requires its own approval before anything is sent.",
  readTitle: "Read Gmail messages",
  readDetail: "Required to review mail and create drafts.",
  included: "Included",
  sendTitle: "Send email as you",
  sendDetail:
    "Optional. Lets Vrooli Mail send from this mailbox after you separately approve a message and grant send access.",
  modifyTitle: "Organize mail",
  modifyDetail: "Optional. Labels, archive, and read or unread actions.",
  reauthorizeTitle: "Show Google consent again",
  reauthorizeDetail: "Use this when reconnecting an existing Google account.",
  backClient: "Back",
  continueGoogle: "Continue to Google",
  startingGoogle: "Preparing Google sign-in…",
  signInHint:
    "You will leave Vrooli briefly to sign in with Google. You return here automatically after choosing an account.",
  accountTitle: "Choose the Google account",
  accountIntro:
    "Google signed in successfully. Choose which account to connect. Selecting an account creates the connection; it does not send mail or approve messages.",
  checkingAccounts: "Checking verified Google accounts…",
  checkAccounts: "Check again",
  noAccounts: "No Google account is ready yet. Finish Google sign-in, then check again.",
  provisioning: "Google is still preparing this account.",
  permissions: "Permissions",
  useForMail: "Also bind this account to Vrooli Mail",
  useForMailHint:
    "Adds the mailbox binding used by Vrooli Mail. Sending and message approvals stay separate.",
  connectAccount: "Connect this account",
  connectingAccount: "Connecting…",
  connectedTitle: "Gmail account connected",
  connectedDetail: "{{email}} is connected and now appears in Integrations → Accounts.",
  mailBound: "Bound to Vrooli Mail",
  mailNotBound: "Not yet bound to Vrooli Mail",
  mailAccountId: "Vrooli Mail account ID",
  connectAnother: "Connect another Google account",
  done: "Done",
  tryAgain: "Try again",
  startOver: "Start over",
  returnCancelled: "Google sign-in was canceled. Nothing was connected.",
  returnFailed: "We could not verify the Google account. Please try again.",
  returnSignIn:
    "Your Vrooli owner session was not available. Return to Integrations and try again.",
  requestError: "Google setup could not be completed. Please try again.",
  scopeRead: "Read Gmail",
  scopeSend: "Send Gmail",
  scopeModify: "Organize Gmail",
  scopeIdentity: "Verify account",
};

export type GoogleAccountStep = "client" | "access" | "account";
export type GoogleClientKind = "web" | "desktop";

export interface GoogleAccountProfile {
  id: string;
  kind: GoogleClientKind;
  clientId: string;
  redirectUri: string;
  secretConfigured?: boolean;
}

export interface GoogleAccountCandidate {
  id: string;
  email: string;
  scopes: string[];
  status: "provisioning" | "pending_selection" | "selected";
  connectionId?: string;
  mailBound?: boolean;
  mailAccountId?: string;
}

export interface GoogleAccountReturn {
  status: "connected" | "error";
  reason?: string;
  candidateId?: string;
}

export interface GoogleConnectOutcome {
  connectionId?: string;
  mailBound?: boolean;
  mailAccountId?: string;
}

export interface GoogleAccountConnectProps {
  callbackUri: string;
  profileId?: string;
  profile?: GoogleAccountProfile | null;
  profileLoading?: boolean;
  candidates?: GoogleAccountCandidate[];
  candidatesLoading?: boolean;
  oauthReturn?: GoogleAccountReturn;
  busy?: boolean;
  pendingAction?: string;
  error?: string;
  notice?: string;
  initialStep?: GoogleAccountStep;
  onSaveProfile: (input: {
    id: string;
    kind: GoogleClientKind;
    clientId: string;
    redirectUri: string;
    clientSecret: string;
  }) => Promise<void>;
  onStartAuthorization: (options: {
    requestSendAccess: boolean;
    requestModifyAccess: boolean;
    reauthorize: boolean;
  }) => Promise<void>;
  onRefreshCandidates: () => Promise<void>;
  onConnectAccount: (
    candidateId: string,
    options: { useForMail: boolean },
  ) => Promise<GoogleConnectOutcome | undefined> | GoogleConnectOutcome | undefined;
  onClose: () => void;
  onDone?: () => void;
  strings?: Partial<GoogleAccountConnectStrings>;
  className?: string;
}

const VERSION = "1.0.0";

const styles = `
[data-rcl-google-connect] {
  container: rcl-google-connect / inline-size;
  display: grid;
  gap: var(--space-md);
  min-inline-size: 0;
  color: var(--color-foreground);
  overflow-wrap: break-word;
}
[data-rcl-google-connect] * { box-sizing: border-box; }
[data-rcl-google-header] {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  justify-content: space-between;
  gap: var(--space-sm);
  min-inline-size: 0;
}
[data-rcl-google-title-group] { display: grid; gap: var(--space-3xs); min-inline-size: 0; max-inline-size: 48rem; }
[data-rcl-google-title] { margin: 0; font: var(--text-title); color: var(--color-foreground); }
[data-rcl-google-subtitle] { margin: 0; font: var(--text-body); color: var(--color-muted-foreground); }
[data-rcl-google-steps] {
  display: flex;
  flex-wrap: wrap;
  gap: var(--space-2xs);
  margin: 0;
  padding: 0;
  list-style: none;
  min-inline-size: 0;
}
[data-rcl-google-step] {
  display: inline-flex;
  align-items: center;
  gap: var(--space-2xs);
  min-block-size: var(--tap-target-min);
  padding-inline: var(--space-sm);
  border: var(--border-hairline) solid var(--color-border);
  border-radius: var(--radius-pill);
  background: var(--color-surface);
  color: var(--color-muted-foreground);
  font: var(--text-label);
  min-inline-size: 0;
}
[data-rcl-google-step][data-state="active"] {
  border-color: color-mix(in srgb, var(--color-primary) 48%, var(--color-border));
  background: color-mix(in srgb, var(--color-primary) 12%, var(--color-surface));
  color: var(--color-foreground);
  font-weight: 700;
}
[data-rcl-google-step][data-state="done"] { color: var(--color-foreground); }
[data-rcl-google-step-index] {
  display: inline-grid;
  place-items: center;
  flex: 0 0 auto;
  inline-size: 1.35rem;
  block-size: 1.35rem;
  border-radius: var(--radius-pill);
  background: color-mix(in srgb, currentColor 13%, transparent);
  font-variant-numeric: tabular-nums;
  font-size: .78em;
}
[data-rcl-google-panel] {
  display: grid;
  gap: var(--space-md);
  min-inline-size: 0;
  padding: var(--space-lg);
  border: var(--border-hairline) solid var(--color-border);
  border-radius: var(--radius-panel);
  background: var(--color-surface-raised);
  box-shadow: var(--elev-raised);
}
[data-rcl-google-panel-heading] { display: grid; gap: var(--space-3xs); min-inline-size: 0; }
[data-rcl-google-panel-heading] h2 { margin: 0; font: var(--text-heading-sm); color: var(--color-foreground); }
[data-rcl-google-panel-heading] p { margin: 0; font: var(--text-body); color: var(--color-muted-foreground); }
[data-rcl-google-grid] { display: grid; gap: var(--space-md); align-items: start; min-inline-size: 0; }
@container rcl-google-connect (min-width: 48rem) {
  [data-rcl-google-grid="split"] { grid-template-columns: minmax(0, 1.1fr) minmax(18rem, .9fr); }
}
[data-rcl-google-instructions] {
  display: grid;
  gap: var(--space-xs);
  min-inline-size: 0;
  padding: var(--space-md);
  border: var(--border-hairline) solid var(--color-border);
  border-radius: var(--radius-control);
  background: var(--color-surface);
}
[data-rcl-google-instructions] h3 { margin: 0; font: var(--text-label); color: var(--color-foreground); }
[data-rcl-google-instruction-list] {
  display: grid;
  gap: var(--space-2xs);
  margin: 0;
  padding-inline-start: 1.25rem;
  color: var(--color-foreground);
  font: var(--text-body-sm);
}
[data-rcl-google-instruction-list] li { min-inline-size: 0; }
[data-rcl-google-link] { color: var(--color-primary); text-decoration: underline; text-underline-offset: .15em; }
[data-rcl-google-link]:focus-visible { outline: var(--border-strong) solid var(--color-focus); outline-offset: var(--space-3xs); }
[data-rcl-google-callback] {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--space-2xs);
  margin-block-start: var(--space-2xs);
  min-inline-size: 0;
}
[data-rcl-google-callback] code {
  flex: 1 1 16rem;
  min-inline-size: 0;
  padding: var(--space-2xs) var(--space-xs);
  border: var(--border-hairline) solid var(--color-border);
  border-radius: var(--radius-control);
  background: var(--color-field);
  color: var(--color-foreground);
  font-family: var(--font-mono);
  font-size: .82rem;
  overflow-wrap: anywhere;
}
[data-rcl-google-form] { display: grid; gap: var(--space-sm); min-inline-size: 0; }
[data-rcl-google-actions] { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-xs); min-inline-size: 0; }
[data-rcl-google-actions][data-align="end"] { justify-content: flex-end; }
[data-rcl-google-saved] {
  display: grid;
  gap: var(--space-xs);
  padding: var(--space-md);
  border: var(--border-hairline) solid var(--color-border);
  border-radius: var(--radius-control);
  background: var(--color-surface);
}
[data-rcl-google-saved] > strong { font: var(--text-body); color: var(--color-foreground); }
[data-rcl-google-saved] > span { font: var(--text-body-sm); color: var(--color-muted-foreground); overflow-wrap: anywhere; }
[data-rcl-google-permission] {
  display: grid;
  gap: var(--space-xs);
  min-inline-size: 0;
  padding: var(--space-sm);
  border: var(--border-hairline) solid var(--color-border);
  border-radius: var(--radius-control);
  background: var(--color-surface);
}
[data-rcl-google-permission][data-required="true"] {
  border-color: color-mix(in srgb, var(--color-success) 36%, var(--color-border));
  background: color-mix(in srgb, var(--color-success) 7%, var(--color-surface));
}
[data-rcl-google-permission-title] { display: flex; flex-wrap: wrap; align-items: center; gap: var(--space-2xs); font: var(--text-label); color: var(--color-foreground); }
[data-rcl-google-required] { font: var(--text-caption); color: var(--color-success-foreground); font-weight: 700; }
[data-rcl-google-permission] p { margin: 0; font: var(--text-body-sm); color: var(--color-muted-foreground); }
[data-rcl-google-candidates] { display: grid; gap: var(--space-sm); min-inline-size: 0; }
[data-rcl-google-candidate] {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: var(--space-sm);
  padding: var(--space-md);
  border: var(--border-hairline) solid var(--color-border);
  border-radius: var(--radius-control);
  background: var(--color-surface);
  min-inline-size: 0;
}
[data-rcl-google-candidate] > div > strong { display: block; font: var(--text-body); color: var(--color-foreground); overflow-wrap: anywhere; }
[data-rcl-google-candidate] > div > span { display: block; font: var(--text-caption); color: var(--color-muted-foreground); overflow-wrap: anywhere; }
[data-rcl-google-mail-option] {
  display: grid;
  gap: var(--space-2xs);
  padding: var(--space-sm);
  border: var(--border-hairline) solid var(--color-border);
  border-radius: var(--radius-control);
  background: var(--color-surface);
}
[data-rcl-google-mail-option] p { margin: 0; font: var(--text-caption); color: var(--color-muted-foreground); }
[data-rcl-google-success] {
  display: grid;
  gap: var(--space-sm);
  padding: var(--space-lg);
  border: var(--border-hairline) solid color-mix(in srgb, var(--color-success) 42%, var(--color-border));
  border-radius: var(--radius-panel);
  background: color-mix(in srgb, var(--color-success) 8%, var(--color-surface-raised));
}
[data-rcl-google-success] h2 { margin: 0; font: var(--text-heading-sm); color: var(--color-foreground); }
[data-rcl-google-success] p { margin: 0; font: var(--text-body); color: var(--color-muted-foreground); }
[data-rcl-google-facts] { display: grid; gap: var(--space-2xs); margin: 0; }
[data-rcl-google-facts] div { display: flex; flex-wrap: wrap; gap: var(--space-2xs); font: var(--text-body-sm); }
[data-rcl-google-facts] dt { color: var(--color-muted-foreground); }
[data-rcl-google-facts] dd { margin: 0; color: var(--color-foreground); overflow-wrap: anywhere; }
[data-rcl-google-message] {
  margin: 0;
  padding: var(--space-sm) var(--space-md);
  border: var(--border-hairline) solid var(--color-border);
  border-radius: var(--radius-control);
  background: var(--color-surface);
  font: var(--text-body-sm);
  color: var(--color-foreground);
}
[data-rcl-google-message][data-tone="error"] {
  border-color: color-mix(in srgb, var(--color-danger) 48%, var(--color-border));
  background: color-mix(in srgb, var(--color-danger) 9%, var(--color-surface));
  color: var(--color-foreground);
}
[data-rcl-google-message][data-tone="success"] {
  border-color: color-mix(in srgb, var(--color-success) 40%, var(--color-border));
  background: color-mix(in srgb, var(--color-success) 8%, var(--color-surface));
}
[data-rcl-google-hint] { margin: 0; font: var(--text-caption); color: var(--color-muted-foreground); }
@media (max-width: 40rem) {
  [data-rcl-google-panel] { padding: var(--space-md); }
  [data-rcl-google-actions] > * { flex: 1 1 auto; }
}
@media (prefers-reduced-motion: no-preference) {
  [data-rcl-google-candidate], [data-rcl-google-panel] { transition: border-color var(--dur-quick) var(--ease-standard), background-color var(--dur-quick) var(--ease-standard); }
}
`;

function scopeLabel(scope: string, s: GoogleAccountConnectStrings): string {
  if (scope === "https://www.googleapis.com/auth/gmail.readonly") return s.scopeRead;
  if (scope === "https://www.googleapis.com/auth/gmail.send") return s.scopeSend;
  if (scope === "https://www.googleapis.com/auth/gmail.modify") return s.scopeModify;
  if (scope === "openid" || scope === "email") return s.scopeIdentity;
  return scope;
}

function returnMessage(
  returnValue: GoogleAccountReturn | undefined,
  s: GoogleAccountConnectStrings,
): string | undefined {
  if (!returnValue || returnValue.status !== "error") return undefined;
  if (returnValue.reason === "cancelled") return s.returnCancelled;
  if (returnValue.reason === "sign_in_required") return s.returnSignIn;
  return s.returnFailed;
}

function errorText(reason: unknown, fallback: string): string {
  if (reason instanceof Error && reason.message.trim()) return reason.message;
  return fallback;
}

export function GoogleAccountConnect({
  callbackUri,
  profileId = "default",
  profile,
  profileLoading = false,
  candidates = [],
  candidatesLoading = false,
  oauthReturn,
  busy = false,
  pendingAction,
  error,
  notice,
  initialStep,
  onSaveProfile,
  onStartAuthorization,
  onRefreshCandidates,
  onConnectAccount,
  onClose,
  onDone,
  strings,
  className,
}: GoogleAccountConnectProps) {
  const translate = useStrings();
  const s = Object.fromEntries(
    (Object.keys(GOOGLE_ACCOUNT_CONNECT_STRINGS) as (keyof GoogleAccountConnectStrings)[]).map(
      (key) => [
        key,
        strings?.[key] ??
          translate(`googleAccountConnect.${key}`, GOOGLE_ACCOUNT_CONNECT_STRINGS[key]),
      ],
    ),
  ) as unknown as GoogleAccountConnectStrings;
  const [step, setStep] = useState<GoogleAccountStep>(() => {
    if (initialStep) return initialStep;
    if (oauthReturn) return "account";
    if (profile?.secretConfigured) return "access";
    return "client";
  });
  const [clientId, setClientId] = useState(profile?.clientId ?? "");
  const [hasSecret, setHasSecret] = useState(Boolean(profile?.secretConfigured));
  const [editingClient, setEditingClient] = useState(false);
  const [requestSendAccess, setRequestSendAccess] = useState(false);
  const [requestModifyAccess, setRequestModifyAccess] = useState(false);
  const [reauthorize, setReauthorize] = useState(false);
  const [useForMail, setUseForMail] = useState(true);
  const [localPending, setLocalPending] = useState<string>();
  const [localError, setLocalError] = useState<string>();
  const [localNotice, setLocalNotice] = useState<string>();
  const [copied, setCopied] = useState<"uri" | "prompt" | null>(null);
  const [connected, setConnected] = useState<GoogleAccountCandidate & GoogleConnectOutcome>();
  const secretRef = useRef<HTMLInputElement>(null);
  const copiedTimer = useRef<number>();

  useEffect(() => {
    if (!profile) return;
    setClientId(profile.clientId);
    setHasSecret(Boolean(profile.secretConfigured));
    if (!initialStep && !oauthReturn && profile.secretConfigured) {
      setStep((current) => (current === "client" ? "access" : current));
    }
  }, [profile, initialStep, oauthReturn]);

  useEffect(() => {
    if (oauthReturn) setStep("account");
  }, [oauthReturn]);

  useEffect(
    () => () => {
      if (copiedTimer.current !== undefined) window.clearTimeout(copiedTimer.current);
    },
    [],
  );

  const acting = busy || Boolean(localPending);
  const pending = localPending ?? pendingAction;
  const shownError = localError ?? error ?? returnMessage(oauthReturn, s);
  const shownNotice = localNotice ?? notice;

  const agentPrompt = s.agentPrompt.replace("{{uri}}", callbackUri);

  async function copySetup(target: "uri" | "prompt") {
    try {
      await navigator.clipboard.writeText(target === "uri" ? callbackUri : agentPrompt);
      setCopied(target);
      setLocalError(undefined);
      if (copiedTimer.current !== undefined) window.clearTimeout(copiedTimer.current);
      copiedTimer.current = window.setTimeout(() => {
        setCopied(null);
      }, 2500);
    } catch {
      setLocalError(s.copyFailed);
    }
  }

  async function saveClient(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const id = clientId.trim();
    const secret = secretRef.current?.value.trim() ?? "";
    if (!id) {
      setLocalError(s.clientIdRequired);
      return;
    }
    if (!secret && !hasSecret) {
      setLocalError(s.clientSecretRequired);
      return;
    }
    setLocalPending("save");
    setLocalError(undefined);
    setLocalNotice(undefined);
    try {
      await onSaveProfile({
        id: profileId,
        kind: "web",
        clientId: id,
        redirectUri: callbackUri,
        clientSecret: secret,
      });
      if (secretRef.current) secretRef.current.value = "";
      setHasSecret(hasSecret || Boolean(secret));
      setEditingClient(false);
      setStep("access");
    } catch (reason) {
      setLocalError(errorText(reason, s.requestError));
    } finally {
      setLocalPending(undefined);
    }
  }

  async function startGoogle() {
    setLocalPending("start");
    setLocalError(undefined);
    setLocalNotice(undefined);
    try {
      await onStartAuthorization({ requestSendAccess, requestModifyAccess, reauthorize });
    } catch (reason) {
      setLocalError(errorText(reason, s.requestError));
      setLocalPending(undefined);
    }
  }

  async function refreshAccounts() {
    setLocalPending("candidates");
    setLocalError(undefined);
    try {
      await onRefreshCandidates();
    } catch (reason) {
      setLocalError(errorText(reason, s.requestError));
    } finally {
      setLocalPending(undefined);
    }
  }

  async function connectCandidate(candidate: GoogleAccountCandidate) {
    setLocalPending(`connect:${candidate.id}`);
    setLocalError(undefined);
    try {
      const outcome = await onConnectAccount(candidate.id, { useForMail });
      setConnected({ ...candidate, status: "selected", ...(outcome ?? {}) });
    } catch (reason) {
      setLocalError(errorText(reason, s.requestError));
    } finally {
      setLocalPending(undefined);
    }
  }

  const steps: { id: GoogleAccountStep; label: string }[] = [
    { id: "client", label: s.stepClient },
    { id: "access", label: s.stepAccess },
    { id: "account", label: s.stepAccount },
  ];
  const activeIndex = steps.findIndex((item) => item.id === step);

  return (
    <div data-rcl-google-connect="" className={className}>
      <StyleSheet
        libraryId="react-component-library:GoogleAccountConnect"
        version={VERSION}
        css={styles}
      />
      <header data-rcl-google-header>
        <div data-rcl-google-title-group>
          <h1 data-rcl-google-title>{s.title}</h1>
          <p data-rcl-google-subtitle>{s.subtitle}</p>
        </div>
        <Button type="button" variant="ghost" size="sm" onClick={onClose}>
          {s.back}
        </Button>
      </header>

      <ol data-rcl-google-steps aria-label={s.progressLabel}>
        {steps.map((item, index) => (
          <li
            key={item.id}
            data-rcl-google-step=""
            data-state={item.id === step ? "active" : index < activeIndex ? "done" : "todo"}
            aria-current={item.id === step ? "step" : undefined}
          >
            <span data-rcl-google-step-index aria-hidden="true">
              {index < activeIndex ? "✓" : index + 1}
            </span>
            {item.label}
          </li>
        ))}
      </ol>

      {step === "client" && (
        <section data-rcl-google-panel aria-label={s.clientTitle}>
          <div data-rcl-google-panel-heading>
            <h2>{s.clientTitle}</h2>
            <p>{s.clientIntro}</p>
          </div>
          {profileLoading && (
            <p data-rcl-google-message="" role="status">
              {s.loadingProfile}
            </p>
          )}
          {profile?.secretConfigured && !editingClient && (
            <div data-rcl-google-saved>
              <strong>{s.savedTitle}</strong>
              <span>{s.savedHint.replace("{{client}}", profile.clientId || clientId)}</span>
              <div data-rcl-google-actions>
                <Button
                  type="button"
                  variant="secondary"
                  size="sm"
                  onClick={() => {
                    setEditingClient(true);
                  }}
                >
                  {s.editClient}
                </Button>
                <Button
                  type="button"
                  variant="primary"
                  size="sm"
                  onClick={() => {
                    setStep("access");
                  }}
                >
                  {s.continueAccess}
                </Button>
              </div>
            </div>
          )}
          {(!profile?.secretConfigured || editingClient) && (
            <div data-rcl-google-grid="split">
              <div data-rcl-google-instructions>
                <h3>{s.instructionsTitle}</h3>
                <details>
                  <summary>{s.agentHelp}</summary>
                  <p style={{ overflowWrap: "anywhere" }}>{agentPrompt}</p>
                  <Button type="button" variant="secondary" size="sm" onClick={() => void copySetup("prompt")}>
                    {copied === "prompt" ? s.copied : s.copyPrompt}
                  </Button>
                </details>
                <ol data-rcl-google-instruction-list>
                  <li>
                    {s.instructionsCredentials}{" "}
                    <a
                      data-rcl-google-link=""
                      href="https://console.cloud.google.com/apis/credentials"
                      target="_blank"
                      rel="noopener noreferrer"
                    >
                      {s.openCredentials}
                    </a>
                  </li>
                  <li>{s.instructionsConsent}</li>
                  <li>
                    {s.instructionsGmailApi}{" "}
                    <a
                      data-rcl-google-link=""
                      href="https://console.cloud.google.com/apis/library/gmail.googleapis.com"
                      target="_blank"
                      rel="noopener noreferrer"
                    >
                      {s.enableGmailApi}
                    </a>
                  </li>
                  <li>{s.instructionsClient}</li>
                  <li>
                    {s.instructionsRedirect}
                    <div data-rcl-google-callback>
                      <code data-testid="google-callback-uri">{callbackUri}</code>
                      <Button
                        type="button"
                        variant="secondary"
                        size="sm"
                        onClick={() => void copySetup("uri")}
                      >
                        {copied === "uri" ? s.copied : s.copy}
                      </Button>
                    </div>
                  </li>
                  <li>{s.instructionsPaste}</li>
                </ol>
              </div>
              <form
                data-rcl-google-form
                onSubmit={(event) => {
                  void saveClient(event);
                }}
              >
                <FormField
                  label={s.clientId}
                  required
                  control={
                    <Input
                      name="clientId"
                      data-testid="google-client-id"
                      value={clientId}
                      onChange={(event) => {
                        setClientId(event.currentTarget.value);
                      }}
                      placeholder={s.clientIdPlaceholder}
                      autoComplete="off"
                      spellCheck={false}
                      disabled={acting}
                    />
                  }
                />
                <FormField
                  label={s.clientSecret}
                  required={!hasSecret}
                  description={hasSecret ? s.clientSecretKeep : s.clientSecretHelp}
                  control={
                    <Input
                      ref={secretRef}
                      name="clientSecret"
                      type="password"
                      data-testid="google-client-secret"
                      placeholder={hasSecret ? s.clientSecretKeep : s.clientSecretPlaceholder}
                      autoComplete="new-password"
                      spellCheck={false}
                      disabled={acting}
                    />
                  }
                />
                <div data-rcl-google-actions>
                  <Button type="submit" variant="primary" disabled={acting}>
                    {pending === "save" ? s.savingClient : s.saveClient}
                  </Button>
                  {profile?.secretConfigured && (
                    <Button
                      type="button"
                      variant="ghost"
                      size="sm"
                      disabled={acting}
                      onClick={() => {
                        setEditingClient(false);
                        setLocalError(undefined);
                      }}
                    >
                      {s.backClient}
                    </Button>
                  )}
                </div>
              </form>
            </div>
          )}
          {profile?.secretConfigured && !editingClient && (
            <div data-rcl-google-actions data-align="end">
              <Button
                type="button"
                variant="primary"
                disabled={acting}
                onClick={() => {
                  setStep("access");
                }}
              >
                {s.continueAccess}
              </Button>
            </div>
          )}
        </section>
      )}

      {step === "access" && (
        <section data-rcl-google-panel aria-label={s.accessTitle}>
          <div data-rcl-google-panel-heading>
            <h2>{s.accessTitle}</h2>
            <p>{s.accessIntro}</p>
          </div>
          <div data-rcl-google-permission data-required="true">
            <div data-rcl-google-permission-title>
              {s.readTitle}
              <span data-rcl-google-required="">{s.included}</span>
            </div>
            <p>{s.readDetail}</p>
          </div>
          <Checkbox
            label={s.sendTitle}
            description={s.sendDetail}
            checked={requestSendAccess}
            onCheckedChange={setRequestSendAccess}
            disabled={acting}
            data-testid="google-send-access"
          />
          <Checkbox
            label={s.modifyTitle}
            description={s.modifyDetail}
            checked={requestModifyAccess}
            onCheckedChange={setRequestModifyAccess}
            disabled={acting}
            data-testid="google-modify-access"
          />
          <Checkbox
            label={s.reauthorizeTitle}
            description={s.reauthorizeDetail}
            checked={reauthorize}
            onCheckedChange={setReauthorize}
            disabled={acting}
            data-testid="google-reauthorize"
          />
          <p data-rcl-google-hint>{s.signInHint}</p>
          <div data-rcl-google-actions data-align="end">
            <Button
              type="button"
              variant="secondary"
              disabled={acting}
              onClick={() => {
                setStep("client");
              }}
            >
              {s.backClient}
            </Button>
            <Button
              type="button"
              variant="primary"
              disabled={acting}
              onClick={() => void startGoogle()}
            >
              {pending === "start" ? s.startingGoogle : s.continueGoogle}
            </Button>
          </div>
        </section>
      )}

      {step === "account" && (
        <section data-rcl-google-panel aria-label={s.accountTitle}>
          {connected ? (
            <div data-rcl-google-success role="status">
              <h2>{s.connectedTitle}</h2>
              <p>{s.connectedDetail.replace("{{email}}", connected.email)}</p>
              <dl data-rcl-google-facts>
                {connected.connectionId && (
                  <div>
                    <dt>Connection</dt>
                    <dd>{connected.connectionId}</dd>
                  </div>
                )}
                <div>
                  <dt>Vrooli Mail</dt>
                  <dd>{connected.mailBound ? s.mailBound : s.mailNotBound}</dd>
                </div>
                {connected.mailAccountId && (
                  <div>
                    <dt>{s.mailAccountId}</dt>
                    <dd>{connected.mailAccountId}</dd>
                  </div>
                )}
              </dl>
              <div data-rcl-google-actions>
                <Button type="button" variant="primary" onClick={onDone ?? onClose}>
                  {s.done}
                </Button>
              </div>
            </div>
          ) : (
            <>
              <div data-rcl-google-panel-heading>
                <h2>{s.accountTitle}</h2>
                <p>{s.accountIntro}</p>
              </div>
              {candidatesLoading && (
                <p data-rcl-google-message="" role="status">
                  {s.checkingAccounts}
                </p>
              )}
              {!candidatesLoading && candidates.length === 0 && (
                <p data-rcl-google-message="" role="status">
                  {s.noAccounts}
                </p>
              )}
              {candidates.length > 0 && (
                <div data-rcl-google-candidates>
                  {candidates.map((candidate) => {
                    const selected = candidate.status === "selected";
                    const provisioning = candidate.status === "provisioning";
                    return (
                      <div
                        key={candidate.id}
                        data-rcl-google-candidate=""
                        data-testid={`google-candidate-${candidate.id}`}
                      >
                        <div>
                          <strong>{candidate.email}</strong>
                          <span>
                            {s.permissions}:{" "}
                            {candidate.scopes.map((scope) => scopeLabel(scope, s)).join(", ")}
                          </span>
                          {provisioning && <span>{s.provisioning}</span>}
                        </div>
                        {selected ? (
                          <strong>{s.connectedTitle}</strong>
                        ) : (
                          <Button
                            type="button"
                            variant="primary"
                            size="sm"
                            disabled={acting || provisioning}
                            onClick={() => void connectCandidate(candidate)}
                          >
                            {pending === `connect:${candidate.id}`
                              ? s.connectingAccount
                              : s.connectAccount}
                          </Button>
                        )}
                      </div>
                    );
                  })}
                </div>
              )}
              {candidates.some((candidate) => candidate.status === "pending_selection") && (
                <div data-rcl-google-mail-option>
                  <Checkbox
                    label={s.useForMail}
                    checked={useForMail}
                    onCheckedChange={setUseForMail}
                    disabled={acting}
                    data-testid="google-use-for-mail"
                  />
                  <p>{s.useForMailHint}</p>
                </div>
              )}
              <div data-rcl-google-actions>
                <Button
                  type="button"
                  variant="secondary"
                  disabled={acting}
                  onClick={() => void refreshAccounts()}
                >
                  {pending === "candidates" ? s.checkingAccounts : s.checkAccounts}
                </Button>
                <Button
                  type="button"
                  variant="ghost"
                  disabled={acting}
                  onClick={() => {
                    setStep("access");
                  }}
                >
                  {s.startOver}
                </Button>
              </div>
            </>
          )}
        </section>
      )}

      {shownError && (
        <p data-rcl-google-message="" data-tone="error" role="alert">
          {shownError}
        </p>
      )}
      {shownNotice && (
        <p data-rcl-google-message="" data-tone="success" role="status">
          {shownNotice}
        </p>
      )}
    </div>
  );
}

export default GoogleAccountConnect;
