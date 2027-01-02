import { useState, type FormEvent } from 'react';
import { Link, Navigate } from 'react-router-dom';
import { useUserAuth } from '../../../app/providers/useUserAuth';
import { decideDeviceSignIn, isApiError, reviewDeviceSignIn, type DeviceReview } from '../../../shared/api';
import { AuthPageLayout } from '../../../shared/ui/AuthPageLayout';

const login = '/auth/login?next=%2Fauth%2Fdevice';

/**
 * A computer shows a short code; the signed-in person types it here and says
 * whether that computer may use their account. The code is never read from the
 * address, so a link cannot fill it in for them.
 */
export default function DeviceConsent() {
  const { user, isAuthenticated, isSessionLoading } = useUserAuth();
  if (isSessionLoading) return <AuthPageLayout title="Checking your account"><p role="status">Loading…</p></AuthPageLayout>;
  if (!isAuthenticated || !user) return <Navigate replace to={login} />;
  return <Approve key={user.id} />;
}

type Step =
  | { at: 'code'; problem?: string }
  | { at: 'review'; code: string; review: DeviceReview }
  | { at: 'done'; approved: boolean; computer: string };

function problemFor(error: unknown): string {
  if (isApiError(error)) {
    if (error.status === 401 || error.status === 403) return 'Sign in again, then type the code.';
    if (error.status === 409) return 'That code is not waiting. Check it, or start again on the computer.';
    if (error.status === 429) return 'Too many codes. Try again in a few minutes.';
  }
  return 'We couldn’t reach Vrooli. Check your connection and try again.';
}

function Approve() {
  const [typed, setTyped] = useState('');
  const [step, setStep] = useState<Step>({ at: 'code' });
  const [busy, setBusy] = useState(false);

  async function review(event: FormEvent) {
    event.preventDefault();
    if (busy || !typed.trim()) return;
    setBusy(true);
    try {
      setStep({ at: 'review', code: typed.trim(), review: await reviewDeviceSignIn(typed.trim()) });
    } catch (error) {
      setStep({ at: 'code', problem: problemFor(error) });
    } finally { setBusy(false); }
  }

  async function decide(action: 'approve' | 'deny') {
    if (busy || step.at !== 'review') return;
    setBusy(true);
    try {
      await decideDeviceSignIn(step.code, step.review.revision, action);
      setStep({ at: 'done', approved: action === 'approve', computer: step.review.computer });
    } catch (error) {
      setStep({ at: 'code', problem: problemFor(error) });
    } finally { setBusy(false); }
  }

  if (step.at === 'done') {
    return (
      <AuthPageLayout title={step.approved ? `${step.computer} is signing in` : 'Nothing was signed in'} day={step.approved} lights={7}>
        <p role="status">{step.approved ? 'Go back to the computer. It finishes on its own in a few seconds.' : 'You can close this page.'}</p>
      </AuthPageLayout>
    );
  }

  if (step.at === 'review') {
    const { computer, address, country, account } = step.review;
    return (
      <AuthPageLayout title={`Sign in ${computer}?`} lights={7} wide>
        <div className="auth-step">
          <p className="hosted-account">This lets the computer use <strong>{account}</strong>: your plan, your support, and your credits within your spending caps. You can end it at any time in Account security.</p>
          <dl className="hosted-destination">
            <dt>Computer</dt><dd>{computer}</dd>
            <dt>Asking from</dt><dd>{country ? `${address} (${country})` : address}</dd>
          </dl>
          <p>Say yes only if you started this on your own computer just now. If someone sent you the code, say no.</p>
          <button type="button" className="button button-primary auth-submit" disabled={busy} onClick={() => { void decide('approve'); }}>Yes, sign in {computer}</button>
          <button type="button" className="button button-secondary auth-submit" disabled={busy} onClick={() => { void decide('deny'); }}>No</button>
          <Link className="auth-link" to={login} replace>Use a different account</Link>
        </div>
      </AuthPageLayout>
    );
  }

  return (
    <AuthPageLayout title="Sign in a computer" subtitle="Type the code your computer is showing." lights={7}>
      <form className="auth-step" onSubmit={(event) => { void review(event); }} noValidate>
        <div className="site-field auth-field" data-invalid={Boolean(step.problem)}>
          <label htmlFor="device-code">Code</label>
          <input id="device-code" name="device-code" value={typed} onChange={(event) => { setTyped(event.target.value); }}
            autoComplete="off" autoCapitalize="characters" spellCheck={false} maxLength={16} placeholder="XXXX-XXXX" />
        </div>
        {step.problem && <p role="alert">{step.problem}</p>}
        <button type="submit" className="button button-primary auth-submit" disabled={busy || !typed.trim()}>Continue</button>
      </form>
    </AuthPageLayout>
  );
}
