import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent } from 'react';
import { Link, useLocation, useNavigate, useSearchParams } from 'react-router-dom';
import { AlertCircle, Check, CheckCircle2, ExternalLink, KeyRound } from 'lucide-react';
import { AuthPageLayout } from '../../../shared/ui/AuthPageLayout';
import {
  authorizeNativeApp,
  getSignInDeliveryStatus,
  isApiError,
  requestMagicLink,
  verifySignInCode,
  beginPasskeyAuthentication,
  finishPasskeyAuthentication,
  beginPasskeyRegistration,
  finishPasskeyRegistration,
  listSocialProviders,
  socialStartUrl,
  socialErrorMessage,
  type BusinessAccount,
  type SocialProvider,
} from '../../../shared/api';
import { useUserAuth } from '../../../app/providers/useUserAuth';
import { useSiteIdentity } from '../../public-landing/site/useSiteIdentity';
import { CodeInput } from '../components/CodeInput';
import { resolveSignInPresentation } from '../apps/registry';
import { AccountChooser } from '../components/AccountChooser';
import { getBrowserBinding } from '../lib/browserBinding';
import { contextProblem, describeScope, flowForContext, hostedReturnPath, rememberNextPath, safeNextPath, signInContextFromSearch } from '../lib/signInContext';
import { continueDesktopLink, finishDesktopLink, redirectBrowser, type Redirect } from '../lib/completeSignIn';
import { mailShortcutFor } from '../lib/mailProviders';
import { credentialToJSON, isConditionalAvailable, isPasskeySupported, toCreationOptions, toRequestOptions } from '../lib/webauthn';

const RESEND_COOLDOWN_SECONDS = 45;

export function isValidEmail(email: string): boolean {
  const trimmed = email.trim();
  const at = trimmed.lastIndexOf('@');
  if (at < 1 || /\s/.test(trimmed)) return false;
  const domain = trimmed.slice(at + 1);
  return domain.includes('.') && !domain.startsWith('.') && !domain.endsWith('.');
}

function describeRequestError(err: unknown): string {
  if (isApiError(err, 'rate_limited')) return 'Too many sign-in requests. Wait a few minutes, then try again.';
  if (isApiError(err) && err.reason === 'delivery_unavailable') return 'We couldn’t send an email, so no sign-in code was issued. Please contact support or try again after email delivery is restored.';
  if (isApiError(err, 'validation')) return err.userMessage || 'Please enter a valid email address.';
  if (isApiError(err, 'network') || isApiError(err, 'timeout')) return 'We couldn’t reach the server. Check your connection and try again.';
  return 'Something went wrong on our side. Please try again.';
}


type Step = 'email' | 'code' | 'choose-account' | 'link-retry' | 'session-retry' | 'done';

function formatCountdown(seconds: number): string {
  return `${String(Math.floor(seconds / 60))}:${String(seconds % 60).padStart(2, '0')}`;
}

export function UserLogin({ redirectTo = redirectBrowser }: { redirectTo?: Redirect }) {
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const identity = useSiteIdentity();
  const { refreshSession } = useUserAuth();
  const context = useMemo(() => signInContextFromSearch(searchParams), [searchParams]);
  const flow = flowForContext(context);
  const problem = context ? contextProblem(context) : null;
  const nextPath = hostedReturnPath(safeNextPath(searchParams.get('next')), useLocation().hash);
  const siteName = identity.brandName || 'your account';
  // Which app sent the person here and why: chooses the mark and headline,
  // never the checks below.
  const presentation = useMemo(() => resolveSignInPresentation({ context, search: searchParams, fallbackName: siteName }), [context, searchParams, siteName]);
  const appName = presentation.appName;
  const purposeCopy = flow === 'desktop_link' ? undefined : presentation.copy;

  const [step, setStep] = useState<Step>('email');
  const [email, setEmail] = useState('');
  const [code, setCode] = useState('');
  const [emailError, setEmailError] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);
  const [passkeyBusy, setPasskeyBusy] = useState(false);
  const [sessionRetry, setSessionRetry] = useState({ offerPasskey: true, verificationUncertain: false });
  const [savePasskeyPrompt, setSavePasskeyPrompt] = useState(false);
  const [challenge, setChallenge] = useState<{ resendAt: number; expiresAt: number }>();
  const [now, setNow] = useState(Date.now);
  const cooldown = challenge ? Math.max(0, Math.ceil((challenge.resendAt - now) / 1000)) : 0;
  const expired = !!challenge && now >= challenge.expiresAt;
  const [accounts, setAccounts] = useState<BusinessAccount[]>([]);
  const [socialProviders, setSocialProviders] = useState<SocialProvider[]>([]);
  const socialError = socialErrorMessage(searchParams.get('social_error'));
  const [deliveryStatus, setDeliveryStatus] = useState('pending');
  const [choosingId, setChoosingId] = useState<string | null>(null);
  const emailRef = useRef<HTMLInputElement>(null);
  const submittingCode = useRef(false);
  // Bumped when the person abandons the code step; a verification that
  // resolves afterwards must not finish a sign-in they walked away from.
  const codeAttempt = useRef(0);
  const deliveryPollingStopped = useRef(false);
  const conditionalAbort = useRef<AbortController | null>(null);

  // A visitor returning to an app approval goes straight back to it; the
  // optional passkey offer would be an extra screen in the middle of consent.
  const returningToApproval = nextPath.startsWith('/auth/hosted#') || nextPath === '/auth/device';
  // The same holds for a visit with a purpose (adding credits): the person is
  // mid-task, so the offer would only stand between them and it.
  const midTask = returningToApproval || Boolean(presentation.purpose);
  const offerSavePrompt = useCallback(() => {
    if (flow !== 'browser' || midTask || !isPasskeySupported()) return false;
    try {
      const dismissedAt = Number(localStorage.getItem('lpbs.passkey.not-now-at') || '0');
      return !dismissedAt || Date.now() - dismissedAt > 30 * 24 * 60 * 60 * 1000;
    } catch { return false; }
  }, [flow, midTask]);

  // Verification has already issued the cookie. A failed session read must
  // retry that read, never consume the proof again or request another email.
  const completeBrowserSignIn = useCallback(async (offerPasskey: boolean, verificationUncertain = false) => {
    setBusy(true);
    setError(null);
    try {
      await refreshSession({ requireAuthenticated: true, expectedEmail: offerPasskey ? email : undefined });
      setStep('done');
      if (offerPasskey && offerSavePrompt()) { setSavePasskeyPrompt(true); return; }
      window.setTimeout(() => { navigate(nextPath, { replace: true }); }, offerPasskey ? 900 : 500);
    } catch {
      setSessionRetry({ offerPasskey, verificationUncertain });
      setStep('session-retry');
      setError(verificationUncertain
        ? 'We couldn’t confirm whether sign-in finished. Try again to check your session.'
        : 'Your sign-in was accepted, but we couldn’t load your session. Try again to finish signing in.');
    } finally {
      setBusy(false);
    }
  }, [email, navigate, nextPath, offerSavePrompt, refreshSession]);

  const signInWithPasskey = useCallback(async () => {
    setEmailError(null);
    if (!isPasskeySupported()) {
      setError('Passkeys are not available in this browser. Continue with email instead.');
      return;
    }
    setPasskeyBusy(true);
    conditionalAbort.current?.abort();
    setError(null);
    try {
      const started = await beginPasskeyAuthentication(context ? JSON.stringify(context) : '');
      const assertion = await navigator.credentials.get({ publicKey: toRequestOptions(JSON.parse(started.optionsJson)) });
      if (!(assertion instanceof PublicKeyCredential)) throw new Error('No passkey assertion was returned.');
      const finished = await finishPasskeyAuthentication(JSON.stringify(credentialToJSON(assertion)), started.ceremonyId, context ? JSON.stringify(context) : '');
      if (!finished.authenticated) throw new Error('Passkey sign-in was not accepted.');
      if (flow === 'native_app' && finished.redirectUrl) {
        setStep('done');
        redirectTo(finished.redirectUrl);
        return;
      }
      if (flow === 'desktop_link' && context) {
        await connectDesktop();
        return;
      }
      await completeBrowserSignIn(false);
    } catch (err) {
      if (err instanceof DOMException && err.name === 'NotAllowedError') {
        setError('Passkey sign-in was cancelled. You can continue with email.');
      } else {
        setError('We couldn’t finish passkey sign-in. Please try email instead.');
      }
    } finally {
      setPasskeyBusy(false);
    }
  // eslint-disable-next-line react-hooks/exhaustive-deps -- connectDesktop reads the same context and redirect.
  }, [context, flow, completeBrowserSignIn, redirectTo]);

  // Social providers are optional. A provider the operator has not configured
  // is not returned, so it is never shown as a dead-end button.
  useEffect(() => {
    let current = true;
    void listSocialProviders().then((providers) => { if (current) setSocialProviders(providers); }).catch(() => {});
    return () => { current = false; };
  }, []);

  // A phone may suspend timers while the user opens their mail app.
  useEffect(() => {
    if (step !== 'code' || !challenge) return;
    let timer: number;
    const sync = () => {
      window.clearTimeout(timer);
      const time = Date.now();
      setNow(time);
      const remaining = challenge.resendAt - time;
      const delay = remaining > 0 ? Math.min(1000, remaining) : challenge.expiresAt - time;
      if (delay > 0) timer = window.setTimeout(sync, Math.min(delay, 2147483647));
    };
    sync();
    document.addEventListener('visibilitychange', sync);
    window.addEventListener('pageshow', sync);
    return () => {
      window.clearTimeout(timer);
      document.removeEventListener('visibilitychange', sync);
      window.removeEventListener('pageshow', sync);
    };
  }, [step, challenge]);

  const sendCode = useCallback(async (address: string, isResend: boolean) => {
    const attempt = codeAttempt.current;
    setBusy(true);
    setError(null);
    setNotice(null);
    rememberNextPath(nextPath);
    try {
      const started = await requestMagicLink(address, { browserBinding: getBrowserBinding(), context });
      if (attempt !== codeAttempt.current) return;
      const received = Date.now();
      setNow(received);
      setChallenge({
        resendAt: received + RESEND_COOLDOWN_SECONDS * 1000,
        expiresAt: Date.parse(started.expires_at ?? ''),
      });
      setCode('');
      setDeliveryStatus('pending');
      deliveryPollingStopped.current = false;
      setStep('code');
      if (isResend) setNotice('New code requested. Earlier codes still work until they expire.');
    } catch (err) {
      if (attempt === codeAttempt.current) setError(describeRequestError(err));
    } finally {
      if (attempt === codeAttempt.current) setBusy(false);
    }
  }, [context, nextPath]);

  useEffect(() => {
    if (step !== 'code' || !email || expired) return;
    let stopped = false;
    let reading = false;
    const poll = async () => {
      if (stopped || reading || deliveryPollingStopped.current) return;
      reading = true;
      try {
        const result = await getSignInDeliveryStatus(email);
        if (!stopped && !deliveryPollingStopped.current) setDeliveryStatus(result.status);
      } catch {
        // Delivery feedback is advisory; code verification remains available.
      } finally {
        reading = false;
      }
    };
    void poll();
    const timer = window.setInterval(() => { void poll(); }, 5_000);
    const timeout = window.setTimeout(() => { stopped = true; window.clearInterval(timer); }, 120_000);
    return () => { stopped = true; window.clearInterval(timer); window.clearTimeout(timeout); };
  }, [email, step, challenge, expired]);

  useEffect(() => {
    if (step !== 'email' || !isPasskeySupported()) return;
    let stopped = false;
    const controller = new AbortController();
    conditionalAbort.current = controller;
    void isConditionalAvailable().then(async (available) => {
      if (!available || stopped || controller.signal.aborted || /^\d+\.\d+\.\d+\.\d+$/.test(window.location.hostname)) return;
      let selected = false;
      try {
        const started = await beginPasskeyAuthentication(context ? JSON.stringify(context) : '', controller.signal);
        // Conditional mediation and the abort signal belong to the credential
        // request, not to its publicKey options.
        const assertion = await navigator.credentials.get({ publicKey: toRequestOptions(JSON.parse(started.optionsJson)), mediation: 'conditional', signal: controller.signal });
        if (stopped || controller.signal.aborted || !(assertion instanceof PublicKeyCredential)) return;
        selected = true;
        const finished = await finishPasskeyAuthentication(JSON.stringify(credentialToJSON(assertion)), started.ceremonyId, context ? JSON.stringify(context) : '');
        if (stopped || controller.signal.aborted) return;
        if (!finished.authenticated) throw new Error('Passkey rejected');
        if (flow === 'native_app' && finished.redirectUrl) { setStep('done'); redirectTo(finished.redirectUrl); return; }
        if (flow === 'desktop_link' && context) { await connectDesktop(); return; }
        await completeBrowserSignIn(false);
      } catch {
        // A background availability check is not a sign-in attempt.
        if (selected && !stopped && !controller.signal.aborted) {
          setError('Passkey sign-in was not accepted. Continue with email.');
        }
      }
    });
    return () => { stopped = true; controller.abort(); if (conditionalAbort.current === controller) conditionalAbort.current = null; };
  // eslint-disable-next-line react-hooks/exhaustive-deps -- connectDesktop reads the same context and redirect.
  }, [context, flow, completeBrowserSignIn, redirectTo, step]);

  const handleEmailSubmit = (event: FormEvent) => {
    event.preventDefault();
    conditionalAbort.current?.abort();
    setError(null);
    const address = email.trim().toLowerCase();
    if (!address) {
      setEmailError('Email is required');
      emailRef.current?.focus();
      return;
    }
    if (!isValidEmail(address)) {
      setEmailError('Please enter a valid email address');
      emailRef.current?.focus();
      return;
    }
    setEmailError(null);
    setEmail(address);
    void sendCode(address, false);
  };

  const submitCode = useCallback(async (value: string) => {
    if (submittingCode.current || value.length !== 6) return;
    submittingCode.current = true;
    deliveryPollingStopped.current = true;
    setBusy(true);
    setError(null);
    setNotice(null);
    const binding = getBrowserBinding();
    const attempt = codeAttempt.current;
    const abandoned = () => attempt !== codeAttempt.current;
    try {
      if (flow === 'native_app' && context) {
        const target = await authorizeNativeApp({ email, code: value, browserBinding: binding }, context);
        if (abandoned()) return;
        setStep('done');
        redirectTo(target);
        return;
      }
      await verifySignInCode(email, value, binding);
      if (abandoned()) return;
      if (flow === 'desktop_link' && context) {
        await connectDesktop();
        return;
      }
      await completeBrowserSignIn(true);
    } catch (err) {
      if (abandoned()) return;
      setCode('');
      if (isApiError(err) && err.reason === 'code_invalid') {
        setError('That code isn’t right or has expired. Check your latest email and try again.');
      } else if (isApiError(err, 'rate_limited')) {
        setError('Too many incorrect codes. Request a new code in a few minutes.');
      } else if ((isApiError(err, 'network') || isApiError(err, 'timeout')) && flow === 'browser') {
        await completeBrowserSignIn(true, true);
      } else if (isApiError(err, 'network') || isApiError(err, 'timeout')) {
        setError('We couldn’t reach the server. Check your connection and try again.');
      } else if (err instanceof Error && !isApiError(err)) {
        setError(err.message);
      } else {
        setError('We couldn’t finish signing you in. Please try again.');
      }
    } finally {
      submittingCode.current = false;
      setBusy(false);
    }
  // eslint-disable-next-line react-hooks/exhaustive-deps -- connectDesktop reads the same context and redirect.
  }, [context, email, flow, completeBrowserSignIn, redirectTo]);

  // Runs after the browser is signed in; a failure here is retried without a
  // new code because the code has already been used.
  async function connectDesktop() {
    if (!context) return;
    try {
      const outcome = await continueDesktopLink(context, redirectTo);
      if (outcome.kind === 'choose-account') {
        setAccounts(outcome.accounts);
        setStep('choose-account');
        return;
      }
      setStep('done');
    } catch (err) {
      setError(err instanceof Error && !isApiError(err) ? err.message : 'We couldn’t connect the app. Please try again.');
      setStep('link-retry');
    }
  }

  const chooseAccount = async (accountId: string) => {
    if (!context) return;
    setChoosingId(accountId);
    setError(null);
    try {
      await finishDesktopLink(context, accountId, redirectTo);
      setStep('done');
    } catch (err) {
      setError(err instanceof Error && !isApiError(err) ? err.message : 'We couldn’t connect that account. Please try again.');
    } finally {
      setChoosingId(null);
    }
  };

  const savePasskey = async () => {
    setPasskeyBusy(true); setError(null);
    try {
      const started = await beginPasskeyRegistration();
      const credential = await navigator.credentials.create({ publicKey: toCreationOptions(JSON.parse(started.optionsJson)) });
      if (!(credential instanceof PublicKeyCredential)) throw new Error('No passkey was created');
      await finishPasskeyRegistration(JSON.stringify(credentialToJSON(credential)), started.ceremonyId);
      setSavePasskeyPrompt(false); setStep('done');
      window.setTimeout(() => { navigate(nextPath, { replace: true }); }, 500);
    } catch { setError('We couldn’t save a passkey right now. You can add one later in Account Security.'); }
    finally { setPasskeyBusy(false); }
  };

  const dismissSavePasskey = () => {
    try { localStorage.setItem('lpbs.passkey.not-now-at', String(Date.now())); } catch { /* optional browser storage */ }
    setSavePasskeyPrompt(false); setStep('done');
    window.setTimeout(() => { navigate(nextPath, { replace: true }); }, 500);
  };

  const expiryText = useMemo(() => {
    const time = new Date(challenge?.expiresAt ?? NaN);
    if (Number.isNaN(time.getTime())) return 'The code expires in 15 minutes.';
    return `The code expires at ${time.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit' })}.`;
  }, [challenge]);

  const { app } = presentation;
  const mailShortcut = mailShortcutFor(email);

  if (problem) {
    return (
      <AuthPageLayout pageTitle="Sign in" app={app} stepKey="problem">
        <div className="auth-step auth-status" role="alert">
          <span className="auth-status-mark auth-status-danger" aria-hidden="true"><AlertCircle /></span>
          <h1>We can’t continue this sign-in</h1>
          <p>{problem}</p>
          <Link className="button button-secondary" to="/auth/login">Sign in to the website instead</Link>
        </div>
      </AuthPageLayout>
    );
  }

  if (step === 'done') {
    return (
      <AuthPageLayout pageTitle="Signed in" app={app} day stepKey="done">
        <div className="auth-step auth-status" role="status" aria-live="polite">
          <span className="auth-status-mark auth-status-success" aria-hidden="true"><CheckCircle2 /></span>
          <h1>You’re signed in</h1>
          {savePasskeyPrompt ? <>
            <p>Skip the code next time? Save a passkey on this device.</p>
            <button type="button" className="button button-primary" onClick={() => { void savePasskey(); }} disabled={passkeyBusy} data-testid="save-passkey-button">Save a passkey</button>
            <button type="button" className="button button-secondary" onClick={dismissSavePasskey} disabled={passkeyBusy}>Not now</button>
          </> : <p>{flow === 'browser' ? 'Taking you there now…' : `Returning you to ${appName}. You can close this tab once it opens.`}</p>}
          {error && <p className="auth-alert" role="alert"><AlertCircle aria-hidden="true" />{error}</p>}
        </div>
      </AuthPageLayout>
    );
  }

  if (step === 'session-retry') {
    return (
      <AuthPageLayout pageTitle="Finish signing in" app={app} lights={6} stepKey="session-retry">
        <div className="auth-step auth-status" role="alert">
          <span className="auth-status-mark auth-status-warning" aria-hidden="true"><AlertCircle /></span>
          <h1>Finish signing in</h1>
          <p>{error}</p>
          <button type="button" className="button button-primary" disabled={busy} onClick={() => { void completeBrowserSignIn(sessionRetry.offerPasskey, sessionRetry.verificationUncertain); }}>
            {busy ? 'Checking your session…' : 'Try again'}
          </button>
          <Link className="button button-secondary" to="/auth/login" reloadDocument>Start a new sign-in</Link>
        </div>
      </AuthPageLayout>
    );
  }

  if (step === 'link-retry') {
    return (
      <AuthPageLayout pageTitle={`Connect ${appName}`} app={app} lights={7} stepKey="link-retry">
        <div className="auth-step auth-status" role="alert">
          <span className="auth-status-mark auth-status-warning" aria-hidden="true"><AlertCircle /></span>
          <h1>You’re signed in, but {appName} isn’t connected yet</h1>
          <p>{error}</p>
          <button type="button" className="button button-primary" disabled={busy} onClick={() => { setBusy(true); setError(null); void connectDesktop().finally(() => { setBusy(false); }); }}>
            Try connecting again
          </button>
        </div>
      </AuthPageLayout>
    );
  }

  if (step === 'choose-account') {
    return (
      <AuthPageLayout pageTitle="Choose an account" app={app} lights={7} stepKey="choose">
        <AccountChooser appName={appName} accounts={accounts} busyId={choosingId} onChoose={(id) => { void chooseAccount(id); }} />
        {error && <p className="auth-alert" role="alert"><AlertCircle aria-hidden="true" />{error}</p>}
      </AuthPageLayout>
    );
  }

  if (step === 'code') {
    return (
      <AuthPageLayout pageTitle="Check your email" app={app} lights={code.length} below={<Link className="auth-link" to="/contact">Can’t open that email?</Link>} stepKey="code">
        <form
          className="auth-step"
          noValidate
          aria-busy={busy}
          onSubmit={(event) => { event.preventDefault(); void submitCode(code); }}
        >
          <header className="auth-head">
            <h1>Check your email</h1>
            <p>We sent six digits to <strong className="auth-email">{email}</strong></p>
          </header>

          <CodeInput
            value={code}
            onChange={(value) => { setCode(value); if (error) setError(null); }}
            onComplete={(value) => { void submitCode(value); }}
            disabled={busy}
            invalid={Boolean(error)}
            autoFocus
            label="Six-digit sign-in code"
            describedBy="auth-code-feedback"
            testId="code-input"
          />

          <div id="auth-code-feedback" className="auth-feedback" aria-live="polite">
            {error
              ? <p className="auth-alert" role="alert"><AlertCircle aria-hidden="true" />{error}</p>
              : expired
                ? <p className="auth-alert" role="status"><AlertCircle aria-hidden="true" />That code ran out. Send a new one.</p>
              : notice && !['delivered', 'rejected', 'deferred'].includes(deliveryStatus)
                ? <p className="auth-notice"><CheckCircle2 aria-hidden="true" />{notice}</p>
                : deliveryStatus === 'delivered'
                  ? <p className="auth-notice"><CheckCircle2 aria-hidden="true" />Delivered to your mail server</p>
                  : deliveryStatus === 'rejected'
                    ? <p className="auth-alert" role="status"><AlertCircle aria-hidden="true" />We couldn’t deliver this code. Check the address or request another code.</p>
                    : deliveryStatus === 'deferred'
                      ? <p className="auth-alert" role="status"><AlertCircle aria-hidden="true" />Your mail server is delaying this message.</p>
                      : <p className="auth-hint">{expiryText} The link in the email works too.</p>}
          </div>

          <button type="submit" className="button button-primary auth-submit" disabled={busy || code.length !== 6} data-testid="verify-code-button">
            {busy ? <><span className="site-spinner" aria-hidden="true" />Checking…</> : <>Continue</>}
          </button>

          {mailShortcut && (
            <a className="button button-secondary auth-submit" href={mailShortcut.href} target="_blank" rel="noreferrer noopener">
              {mailShortcut.label}<ExternalLink aria-hidden="true" />
            </a>
          )}
          <div className="auth-links">
            <button type="button" className="auth-link" disabled={busy || cooldown > 0} onClick={() => { void sendCode(email, true); }} data-testid="resend-button">
              {cooldown > 0 ? <span className="auth-tabular">New code in {formatCountdown(cooldown)}</span> : 'Send a new code'}
            </button>
            <button type="button" className="auth-link" onClick={() => {
              codeAttempt.current += 1;
              setBusy(submittingCode.current);
              setChallenge(undefined);
              setStep('email');
              setError(null);
              setNotice(null);
            }}>
              Use a different email
            </button>
          </div>
        </form>
      </AuthPageLayout>
    );
  }

  return (
    <AuthPageLayout pageTitle={flow === 'desktop_link' ? `Connect ${appName}` : 'Sign in'} app={app} below={<Link className="auth-link" to="/contact">Can’t get in?</Link>} wide={flow === 'desktop_link'} stepKey="email">
      <form className="auth-step" onSubmit={handleEmailSubmit} noValidate aria-busy={busy}>
        <header className="auth-head">
          <h1>{purposeCopy ? purposeCopy.headline : flow === 'browser' ? 'Sign in' : `Continue to ${appName}`}</h1>
          <p>{purposeCopy ? purposeCopy.lede : flow === 'browser' ? 'We’ll email you a code. New here? It works the same way.' : 'Sign in to your account first.'}</p>
        </header>

        {context && flow === 'desktop_link' && (
          <div data-testid="desktop-link-consent">
            <p><strong>{appName}</strong> wants to connect to your account on this computer. It will be able to:</p>
            <ul className="auth-scopes">
              {(context.scopes ?? []).map((scope) => (
                <li key={scope}><Check aria-hidden="true" />{describeScope(scope)}</li>
              ))}
            </ul>
          </div>
        )}
        {context && flow === 'native_app' && (
          <p className="auth-fineprint">After you sign in, you’ll return to <strong>{appName}</strong> on this computer.</p>
        )}

        {error && <p className="auth-alert" role="alert"><AlertCircle aria-hidden="true" />{error}</p>}
        {socialError && <p className="auth-alert" role="alert" data-testid="social-error"><AlertCircle aria-hidden="true" />{socialError}</p>}
        <div className="site-field auth-field" data-invalid={Boolean(emailError)}>
          <label htmlFor="email">Email address</label>
            <input
              ref={emailRef}
              id="email"
              type="email"
              name="email"
              value={email}
              onChange={(event) => { setEmail(event.target.value); setEmailError(null); setError(null); }}
              placeholder="you@example.com"
              disabled={busy}
              autoComplete="email webauthn"
              inputMode="email"
              autoCapitalize="none"
              spellCheck={false}
              autoFocus
              aria-invalid={Boolean(emailError)}
              aria-describedby={emailError ? 'email-error' : undefined}
              data-testid="email-input"
            />
          {emailError && <p className="site-field-error" id="email-error" role="alert"><AlertCircle aria-hidden="true" />{emailError}</p>}
        </div>

        <button type="submit" disabled={busy} data-testid="submit-button" className="button button-primary auth-submit">
          {busy ? <><span className="site-spinner" aria-hidden="true" />Sending code…</> : <>Email me a code</>}
        </button>

        {isPasskeySupported() && <>
          <p className="auth-or">or</p>
          <button type="button" disabled={busy || passkeyBusy} className="button button-secondary auth-submit" onClick={() => { void signInWithPasskey(); }} data-testid="passkey-sign-in-button">
            {passkeyBusy ? <><span className="site-spinner" aria-hidden="true" />Checking passkey…</> : <><KeyRound aria-hidden="true" />Use a passkey</>}
          </button>
        </>}

        {socialProviders.length > 0 && <>
          <p className="auth-or">or</p>
          <div className="auth-social">
            {socialProviders.map((provider) => (
              <a key={provider.key} className="button button-secondary auth-submit" href={socialStartUrl(provider.key, nextPath)} data-testid={`social-${provider.key}`}>
                Continue with {provider.display_name}
              </a>
            ))}
          </div>
        </>}

        <p className="auth-fineprint">
          By continuing, you agree to the <Link to="/terms">Terms</Link> and <Link to="/privacy">Privacy Policy</Link>.
        </p>
      </form>
    </AuthPageLayout>
  );
}

export default UserLogin;
