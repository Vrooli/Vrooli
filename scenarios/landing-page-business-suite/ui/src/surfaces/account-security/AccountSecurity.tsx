import { useEffect, useRef, useState } from 'react';
import { Code, ConnectError } from '@connectrpc/connect';
import { Link, Navigate } from 'react-router-dom';
import { beginPasskeyRegistration, completeAccountReauthentication, finishPasskeyRegistration, listAccountSessions, listPasskeys, listSocialProviders, renamePasskey, revokePasskey, socialStartUrl, type PasskeySummary, revokeAccountSession, revokeOtherAccountSessions, startAccountReauthentication, type AccountSession, type LinkedSignInProvider, type SocialProvider, removeProviderLink } from '../../shared/api';
import { credentialToJSON, isPasskeySupported, toCreationOptions, toRequestOptions } from '../user-auth/lib/webauthn';
import { getBrowserBinding } from '../user-auth/lib/browserBinding';
import { useUserAuth } from '../../app/providers/useUserAuth';
import { ResponsiveDialog } from '@vrooli/react-component-library/ResponsiveDialog/1';
import { Button } from '../../shared/ui/button';
import { Input } from '../../shared/ui/input';
import { SiteShell } from '../public-landing/site/SiteShell';
import '../account-hub/account-hub.css';

const META = { title: 'Security', description: 'Passkeys and signed-in devices.', noindex: true };

function passkeyOptions(raw: string): Record<string, unknown> {
  const value: unknown = JSON.parse(raw);
  if (!value || typeof value !== 'object' || Array.isArray(value)) throw new Error('Invalid passkey options');
  return value as Record<string, unknown>;
}

export function AccountSecurity() {
  const { isAuthenticated, isSessionLoading, user } = useUserAuth();
  const accountId = user?.id ?? null;
  if (isSessionLoading) return <SiteShell meta={META}><p role="status">Loading your account…</p></SiteShell>;
  if (!isAuthenticated) return <Navigate to="/auth/login?next=%2Faccount%2Fsecurity" replace />;

  if (!accountId) return <main role="alert">We could not identify your account. Please sign in again.</main>;
  // Reset private data and pending dialogs together when the signed-in account changes.
  return <SecuritySettings key={accountId} />;
}

function providerLabel(provider: LinkedSignInProvider) {
  if (provider.issuer === 'https://accounts.google.com') return 'Google';
  if (provider.issuer === 'https://appleid.apple.com') return 'Apple';
  if (provider.issuer === 'https://github.com') return 'GitHub';
  if (provider.issuer === 'https://x.com') return 'X';
  return provider.issuer;
}

// The issuer each provider's linked subjects carry, so a configured provider
// can be matched to an existing link.
const providerIssuer: Record<string, string> = {
  google: 'https://accounts.google.com',
  github: 'https://github.com',
  x: 'https://x.com',
};

function authMethodLabel(method: string): string {
  if (method === 'email_code') return 'Email code';
  if (method === 'email_link') return 'Email link';
  if (method === 'passkey') return 'Passkey';
  if (method === 'hosted_read') return 'Connected app';
  if (method === 'hosted_connect') return 'Connected computer';
  if (method.startsWith('provider:')) {
    const key = method.slice('provider:'.length);
    return `${key.charAt(0).toUpperCase()}${key.slice(1)} sign-in`;
  }
  return 'Other sign-in';
}

function SecuritySettings() {
  const [providers, setProviders] = useState<LinkedSignInProvider[]>([]);
  const [socialProviders, setSocialProviders] = useState<SocialProvider[]>([]);
  const [pendingConnect, setPendingConnect] = useState<SocialProvider | null>(null);
  const [removing, setRemoving] = useState<LinkedSignInProvider | null>(null);
  const [sessions, setSessions] = useState<AccountSession[]>([]);
  const [message, setMessage] = useState('');
  const [busy, setBusy] = useState(false);
  const [verification, setVerification] = useState<Awaited<ReturnType<typeof startAccountReauthentication>> | null>(null);
  const [verifyError, setVerifyError] = useState('');
  const codeInput = useRef<HTMLInputElement>(null);
  const [code, setCode] = useState('');
  useEffect(() => {
    let current = true;
    void listAccountSessions().then((response) => { if (current) { setSessions(response.sessions); setProviders(response.providers ?? []); } }).catch(() => { if (current) setMessage('We could not load your active sessions.'); });
    return () => { current = false; };
  }, []);

  // Only providers the operator has configured are returned, so an unconfigured
  // provider is never shown as a button that cannot work.
  useEffect(() => {
    let current = true;
    void listSocialProviders().then((available) => { if (current) setSocialProviders(available); }).catch(() => {});
    return () => { current = false; };
  }, []);

  const revoke = async (session: AccountSession) => {
    setBusy(true);
    setMessage('');
    try {
      await revokeAccountSession(session.id);
      setSessions((current) => current.filter((item) => item.id !== session.id));
    } catch {
      setMessage('That session could not be revoked.');
    } finally {
      setBusy(false);
    }
  };

  const revokeOthers = async () => {
    setBusy(true);
    setMessage('');
    try {
      await revokeOtherAccountSessions();
      setSessions((current) => current.filter((session) => session.current));
      setMessage('Other sessions have been signed out.');
    } catch {
      setMessage('Other sessions could not be signed out.');
    } finally {
      setBusy(false);
    }
  };

  const closeVerification = () => {
    setVerification(null);
    setRemoving(null);
    setPendingConnect(null);
    setCode('');
    setVerifyError('');
  };

  const openReauthentication = async (provider: LinkedSignInProvider | null = null) => {
    setBusy(true);
    setMessage('');
    try {
      setVerification(await startAccountReauthentication());
      setRemoving(provider);
    } catch (error) {
      setMessage(error instanceof ConnectError && error.code === Code.ResourceExhausted
        ? 'Too many requests. Wait 15 minutes before trying again.'
        : 'We could not start identity verification. Please try again.');
    } finally { setBusy(false); }
  };

  // Start a provider link. The server asks for a fresh identity proof before it
  // will attach a sign-in method, so a 403 opens the verification dialog and
  // the connection resumes once the customer verifies.
  const connect = async (provider: SocialProvider) => {
    setBusy(true);
    setMessage('');
    try {
      const response = await fetch(socialStartUrl(provider.key, '/account/security'), {
        method: 'POST',
        credentials: 'include',
        headers: { 'Content-Type': 'application/json', 'X-Lpbs-Browser-Binding': getBrowserBinding() },
      });
      if (response.status === 403) {
        setPendingConnect(provider);
        await openReauthentication();
        return;
      }
      if (!response.ok) {
        setMessage('We could not start that connection. Please try again.');
        return;
      }
      const data: { authorize_url?: string } = await response.json().catch(() => ({}));
      if (typeof data.authorize_url === 'string' && data.authorize_url) {
        window.location.assign(data.authorize_url);
        return;
      }
      setMessage('We could not start that connection. Please try again.');
    } catch {
      setMessage('We could not start that connection. Please try again.');
    } finally { setBusy(false); }
  };

  const verify = async (method: 'email' | 'passkey') => {
    if (!verification || busy) return;
    setBusy(true);
    setVerifyError('');
    try {
      const complete = async () => {
        if (method === 'email') return completeAccountReauthentication(code);
        const credential = await navigator.credentials.get({ publicKey: toRequestOptions(passkeyOptions(verification.passkeyOptionsJson)) });
        if (!(credential instanceof PublicKeyCredential)) throw new Error('No passkey assertion');
        return completeAccountReauthentication('', '', new TextEncoder().encode(JSON.stringify(credentialToJSON(credential))), verification.passkeyCeremonyId);
      };
      if (!(await complete()).reauthenticated) throw new Error('Verification was not confirmed');
      const connecting = pendingConnect;
      closeVerification();
      if (removing) {
        try {
          if (!(await removeProviderLink(removing.id)).removed) throw new Error('Removal not confirmed');
          setProviders(current => current.filter(item => item.id !== removing.id));
          setMessage(`${providerLabel(removing)} was disconnected. You can still sign in by email.`);
        } catch {
          setMessage('We could not confirm the change. Reload this page to check your sign-in methods.');
        }
      } else if (connecting) {
        await connect(connecting);
      } else setMessage('Identity verified for the next few minutes.');
    } catch (error) {
      const limited = error instanceof ConnectError && error.code === Code.ResourceExhausted;
      setVerifyError(limited ? 'Too many attempts. Wait 15 minutes, then request another code.'
        : method === 'passkey' ? 'Passkey verification failed. Try the code from your email.'
        : 'We could not verify that code. Check your email and try again.');
      setCode('');
      codeInput.current?.focus();
    } finally { setBusy(false); }
  };

  const connectable = socialProviders.filter(provider => !providers.some(linked => linked.issuer === providerIssuer[provider.key]));

  return (
    <SiteShell meta={META} width="narrow" signedIn>
      <Link className="account-back" to="/account">Your account</Link>
      <header className="account-head"><div><h1 id="account-security-title">Security</h1><p>Your passkeys, and the devices signed in as you.</p></div></header>
      {message && <p role="status" className="account-say">{message}</p>}
      <div className="security">
        <PasskeySettings busy={busy} setBusy={setBusy} />
        {connectable.length > 0 && <section aria-labelledby="connect-title" className="site-card">
          <h2 id="connect-title">Add a sign-in method</h2>
          <p>Connect an account you already use to sign in without waiting for a code.</p>
          <ul>
            {connectable.map(provider => <li key={provider.key}>
              <div><strong>{provider.display_name}</strong></div>
              <button type="button" className="button button-secondary" disabled={busy} aria-label={`Connect ${provider.display_name}`} onClick={() => { void connect(provider); }}>Connect</button>
            </li>)}
          </ul>
        </section>}
        {providers.length > 0 && <section aria-labelledby="linked-title" className="site-card">
          <h2 id="linked-title">Linked sign-in methods</h2>
          <ul>
            {providers.map(provider => <li key={provider.id} >
              <div><strong>{providerLabel(provider)}</strong>
                {provider.linkedAt && <p>Linked {new Date(Number(provider.linkedAt.seconds) * 1000).toLocaleString()}</p>}
              </div>
              <button type="button" className="button button-secondary" disabled={busy} aria-label={`Disconnect ${providerLabel(provider)}`} onClick={() => void openReauthentication(provider)}>Disconnect</button>
            </li>)}
          </ul>
        </section>}
        <section className="site-card" aria-labelledby="sessions-title">
        <h2 id="sessions-title">Active sessions</h2>
        <ul aria-labelledby="sessions-title">
          {sessions.map((session) => (
            <li key={session.id}>
              <div>
                <strong>{session.deviceLabel || 'Unknown device'}{session.current ? ' · This device' : ''}</strong>
                <span>{session.ipHint && session.ipHint !== 'unknown' ? session.ipHint + ' · ' : ''}{authMethodLabel(session.authMethod)}</span>
              </div>
              {!session.current && <button type="button" className="button button-secondary" onClick={() => void revoke(session)} disabled={busy}>Revoke</button>}
            </li>
          ))}
        </ul>
        {sessions.length === 0 && <p>No active sessions were found.</p>}
        <div className="site-actions">
          <button type="button" className="button button-secondary" onClick={() => void revokeOthers()} disabled={busy}>Sign out elsewhere</button>
          <button type="button" className="button button-secondary" onClick={() => { void openReauthentication(); }} disabled={busy}>Verify identity</button>
        </div>
        </section>
        {verification && <ResponsiveDialog
          open
          onClose={() => { if (!busy) closeVerification(); }}
          contentPadding="comfortable"
          title={removing ? `Disconnect ${providerLabel(removing)}?` : pendingConnect ? `Connect ${pendingConnect.display_name}?` : 'Verify your identity'}
          initialFocusRef={codeInput}
          closeLabel="Close identity verification"
          size="sm"
          contentClassName="space-y-3"
        >
          {removing && <p>You can still sign in by email. Your subscription and credits won’t change.</p>}
          <p>{removing ? 'Enter the six-digit code we emailed you to confirm disconnection.' : pendingConnect ? 'Enter the six-digit code we emailed you to confirm this connection.' : 'Check your sign-in email for a six-digit code. Enter it here to verify this session.'}</p>
          <form className="space-y-3" onSubmit={event => { event.preventDefault(); if (code.length === 6) void verify('email'); }}>
            <label htmlFor="reauth-code">Verification code</label>
            <Input ref={codeInput} id="reauth-code" value={code} onChange={event => { setCode(event.target.value.replace(/[^0-9]/g, '').slice(0, 6)); setVerifyError(''); }} readOnly={busy} inputMode="numeric" autoComplete="one-time-code" aria-describedby={verifyError ? 'reauth-error' : undefined} />
            {verifyError && <p id="reauth-error" role="alert">{verifyError}</p>}
            <div className="flex flex-wrap gap-2">
              <Button type="submit" disabled={busy || code.length !== 6}>{removing ? 'Verify and disconnect' : 'Continue'}</Button>
              {!removing && verification.passkeyOptionsJson && verification.passkeyCeremonyId && isPasskeySupported() &&
                <Button type="button" variant="secondary" onClick={() => void verify('passkey')} disabled={busy}>Use a passkey</Button>}
              <Button type="button" variant="outline" onClick={closeVerification} disabled={busy}>Cancel</Button>
            </div>
          </form>
        </ResponsiveDialog>}
      </div>
    </SiteShell>
  );
}

type PasskeyAction = { kind: 'rename' | 'remove'; passkey: PasskeySummary };

function PasskeySettings({ busy, setBusy }: { busy: boolean; setBusy: (busy: boolean) => void }) {
  const [passkeys, setPasskeys] = useState<PasskeySummary[]>([]);
  const [load, setLoad] = useState<'loading' | 'ready' | 'failed'>('loading');
  const [message, setMessage] = useState('');
  const [action, setAction] = useState<PasskeyAction | null>(null);
  const [name, setName] = useState('');
  const [error, setError] = useState('');
  const heading = useRef<HTMLHeadingElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const cancel = useRef<HTMLButtonElement>(null);

  useEffect(() => {
    if (load !== 'loading') return;
    let current = true;
    void listPasskeys().then((response) => {
      if (!current) return;
      setPasskeys(response.passkeys);
      setLoad('ready');
    }).catch(() => { if (current) setLoad('failed'); });
    return () => { current = false; };
  }, [load]);

  const addPasskey = async () => {
    if (!isPasskeySupported()) { setMessage('This browser does not support passkeys.'); return; }
    setBusy(true); setMessage('');
    try {
      const begin = await beginPasskeyRegistration();
      const credential = await navigator.credentials.create({ publicKey: toCreationOptions(passkeyOptions(begin.optionsJson)) });
      if (!(credential instanceof PublicKeyCredential)) throw new Error('No passkey was created');
      const saved = await finishPasskeyRegistration(JSON.stringify(credentialToJSON(credential)), begin.ceremonyId);
      setPasskeys((current) => [...current, saved]);
      setMessage('Passkey added.');
    } catch (error) {
      setMessage(error instanceof DOMException && error.name === 'InvalidStateError'
        ? 'This device already has a passkey for your account.'
        : 'Passkey registration didn’t finish. Choose Verify identity, then try again.');
    } finally {
      setBusy(false);
    }
  };


  const open = (kind: PasskeyAction['kind'], passkey: PasskeySummary) => {
    setMessage('');
    setError('');
    setName(passkey.nickname || 'Passkey');
    setAction({ kind, passkey });
  };

  const removing = action?.kind === 'remove';
  const nickname = name.trim();
  const valid = nickname.length > 0 && Array.from(nickname).length <= 64;
  const submit = async () => {
    if (!action || busy || (!removing && !valid)) return;
    const { id } = action.passkey;
    setBusy(true);
    setError('');
    try {
      if (removing) {
        const { revoked } = await revokePasskey(id);
        if (!revoked) throw new Error('Removal unconfirmed');
        setPasskeys((current) => current.filter((item) => item.id !== id));
        setMessage('Passkey removed.');
        requestAnimationFrame(() => heading.current?.focus());
      } else {
        const { passkey } = await renamePasskey(id, nickname);
        if (!passkey || passkey.id !== id) throw new Error('Rename unconfirmed');
        setPasskeys((current) => current.map((item) => item.id === id ? { ...item, nickname: passkey.nickname } : item));
        setMessage('Passkey renamed.');
      }
      setAction(null);
    } catch {
      setError(removing
        ? 'We couldn’t confirm removal. Cancel, choose Verify identity, then try again.'
        : 'We couldn’t save this name. Check your connection and try again.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <section aria-labelledby="passkeys-title" className="site-card">
      <h2 id="passkeys-title" ref={heading} tabIndex={-1}>Passkeys</h2>
      {load === 'loading' && <p role="status">Loading passkeys…</p>}
      {load === 'failed' && <>
        <p role="alert">We couldn’t load your passkeys.</p>
        <div className="site-actions"><button type="button" className="button button-secondary" onClick={() => { setLoad('loading'); }}>Try again</button></div>
      </>}
      {load === 'ready' && <>
        {passkeys.length === 0 && <p>No passkeys saved.</p>}
        {message && <p role="status">{message}</p>}
        <ul aria-label="Saved passkeys">
          {passkeys.map((passkey) => (
            <li key={passkey.id}>
              <strong id={`key-${passkey.id}`}>{passkey.nickname || 'Passkey'}</strong>
              <div className="security-actions">
                <button type="button" className="button button-secondary" aria-describedby={`key-${passkey.id}`} disabled={busy} onClick={() => { open('rename', passkey); }}>Rename</button>
                <button type="button" className="button button-secondary" aria-describedby={`key-${passkey.id}`} disabled={busy} onClick={() => { open('remove', passkey); }}>Remove</button>
              </div>
            </li>
          ))}
        </ul>
        {isPasskeySupported()
          ? <div className="site-actions"><button type="button" className="button button-primary" onClick={() => void addPasskey()} disabled={busy}>Add a passkey</button></div>
          : <p>To add a passkey, open this page in a browser that supports passkeys.</p>}
      </>}
      {action && <ResponsiveDialog
        open
        title={removing ? 'Remove passkey?' : 'Rename passkey'}
        closeLabel="Close passkey settings"
        onClose={() => { if (!busy) setAction(null); }}
        initialFocusRef={removing ? cancel : input}
        size="sm"
        contentPadding="comfortable"
        avoidKeyboard
      >
        <form className="space-y-4" onSubmit={(event) => { event.preventDefault(); void submit(); }}>
          {removing ? (
            <p className="[overflow-wrap:anywhere]">You won’t be able to sign in with <strong>{name}</strong> on any device. Make sure you can use another sign-in method first.</p>
          ) : <>
            <label className="grid gap-2">Passkey name
              <Input ref={input} value={name} disabled={busy} aria-invalid={!valid} aria-describedby="name-hint"
                onChange={(event) => { setName(event.target.value); setError(''); }} />
            </label>
            <p id="name-hint">Use 1 to 64 characters.</p>
          </>}
          {error && <p role="alert">{error}</p>}
          <div className="flex flex-wrap justify-end gap-2">
            <Button ref={cancel} variant="outline" disabled={busy} onClick={() => { setAction(null); }}>Cancel</Button>
            <Button type="submit" variant={removing ? 'destructive' : 'default'} disabled={busy || (!removing && !valid)}>
              {removing ? 'Remove passkey' : 'Save'}
            </Button>
          </div>
        </form>
      </ResponsiveDialog>}
    </section>
  );
}

export default AccountSecurity;
