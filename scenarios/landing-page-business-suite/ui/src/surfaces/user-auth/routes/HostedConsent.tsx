import { useEffect, useState } from 'react';
import { Link, Navigate, useLocation } from 'react-router-dom';
import { useUserAuth } from '../../../app/providers/useUserAuth';
import { decideHostedAccount, isApiError, reviewHostedAccount, type HostedReview } from '../../../shared/api';
import { AuthPageLayout } from '../../../shared/ui/AuthPageLayout';
import { hostedReturnPath } from '../lib/signInContext';
import { appPresentationFor } from '../apps/registry';

// account:connect is the only grant that lets an app spend. Keep this list in
// step with lpbsidentity.HostedScopeAllowed; the server enforces it as well.
const connectClients = new Set(['web-console']);
const readScope = 'account:read';
const connectScope = 'account:connect';

type Decision = 'approve' | 'deny';
type Phase = 'loading' | 'review' | 'sending' | 'approved' | 'denied' | 'unavailable' | 'signin' | 'retry' | 'uncertain';

function failure(error: unknown, deciding = false): Phase {
  if (isApiError(error)) {
    if (error.status === 401 || error.status === 403) return 'signin';
    if (error.status === 409) return 'unavailable';
  }
  return deciding ? 'uncertain' : 'retry';
}

export default function HostedConsent() {
  const { hash } = useLocation();
  const { user, isAuthenticated, isSessionLoading } = useUserAuth();
  const valid = hostedReturnPath('/auth/hosted', hash) !== '/auth/hosted';
  const login = '/auth/login?next=%2Fauth%2Fhosted' + hash;
  if (!valid) return <AuthPageLayout title="Open a new request"><p role="alert">Start sign-in from the app you want to connect.</p></AuthPageLayout>;
  if (isSessionLoading) return <AuthPageLayout title="Checking your account"><p role="status">Loading…</p></AuthPageLayout>;
  if (!isAuthenticated || !user) return <Navigate replace to={login} />;
  return <Review key={user.id + hash} id={hash.slice(1)} login={login} />;
}

function Review({ id, login }: { id: string; login: string }) {
  const [phase, setPhase] = useState<Phase>('loading');
  const [review, setReview] = useState<HostedReview>();
  // A restored page may now belong to a different website session. Never
  // restore an old consent form or replay a decision already submitted.
  const reviewing = phase === 'loading' || phase === 'review';
  useEffect(() => {
    if (!reviewing) return;
    let generation = 0;
    let visible = false;
    function hide() {
      visible = false;
      generation++;
      setReview(undefined);
      setPhase('loading');
    }
    function resume() {
      if (visible || document.hidden) return;
      visible = true;
      const request = ++generation;
      void reviewHostedAccount(id).then((data) => {
        if (request !== generation) return;
        const scopeOK = data.scope === readScope || (data.scope === connectScope && connectClients.has(data.client));
        if (!appPresentationFor(data.client) || !scopeOK ||
          !data.revision || !data.account || !data.tenant || !data.installation || !data.principal || !data.workspace ||
          !(Date.parse(data.expires_at) > Date.now())) {
          setPhase('unavailable');
          return;
        }
        setReview(data);
        setPhase('review');
      }).catch((error: unknown) => { if (request === generation) setPhase(failure(error)); });
    }
    const visibility = () => document.hidden ? hide() : resume();
    window.addEventListener('pagehide', hide);
    window.addEventListener('pageshow', resume);
    document.addEventListener('visibilitychange', visibility);
    resume();
    return () => {
      generation++;
      window.removeEventListener('pagehide', hide);
      window.removeEventListener('pageshow', resume);
      document.removeEventListener('visibilitychange', visibility);
    };
  }, [id, reviewing]);

  useEffect(() => {
    if (!review || phase !== 'review') return;
    const timer = window.setTimeout(() => { setPhase('unavailable'); }, Math.max(0, Date.parse(review.expires_at) - Date.now()));
    return () => { window.clearTimeout(timer); };
  }, [review, phase]);

  async function decide(action: Decision) {
    if (phase !== 'review' || !review) return;
    if (Date.now() >= Date.parse(review.expires_at)) { setPhase('unavailable'); return; }
    setPhase('sending');
    try {
      await decideHostedAccount(id, review.revision, action);
      setPhase(action === 'approve' ? 'approved' : 'denied');
    } catch (error) { setPhase(failure(error, true)); }
  }

  const done = phase === 'approved' || phase === 'denied';
  const app = appPresentationFor(review?.client), product = app?.name;
  const connect = review?.scope === connectScope;
  const title = done
    ? (phase === 'approved' ? (connect ? 'Computer connected' : 'Access approved') : 'Access declined')
    : review ? (connect ? `Let ${product} on this computer use your credits?` : `Connect ${product}?`) : 'Review account access';
  const reference = id.slice(0, 8);
  return (
    <AuthPageLayout title={title} app={app} day={phase === 'approved'} lights={7} wide={phase === 'review'}>
      <div className="auth-step">
        {phase === 'loading' && <p role="status">Checking this request…</p>}
        {phase === 'sending' && <p role="status">Saving your decision…</p>}
        {review && phase === 'review' && <>
          {connect
            ? <p className="hosted-account">This lets {product} on the computer named below use the AI credits on <strong>{review.account}</strong>. It can spend only within the spending caps you set for this account, and it cannot change your plan or payment details. You can disconnect it at any time from {product} or from Account security.</p>
            : <p className="hosted-account">Share the plan and credit balance for <strong>{review.account}</strong> with this workspace for one hour. {product} cannot spend credits or change your plan with this access.</p>}
          <dl className="hosted-destination">
            <dt>Machine</dt><dd>{review.installation}</dd>
            <dt>Tenant</dt><dd>{review.tenant}</dd>
            <dt>Reference</dt><dd><code>{reference}</code></dd>
          </dl>
          <details>
            <summary>Workspace and local user IDs</summary>
            <dl className="hosted-destination">
              <dt>Workspace</dt><dd>{review.workspace}</dd>
              <dt>Local user ID</dt><dd>{review.principal}</dd>
            </dl>
          </details>
          {connect
            ? <p>Approve only if you started this on your own computer just now and {product} shows the reference <code>{reference}</code>. If someone sent you this link, decline it.</p>
            : <p>Only approve if you started this request and the reference matches {product}.</p>}
          <button className="button button-primary auth-submit" onClick={() => { void decide('approve'); }}>{connect ? `Allow ${product} to use credits` : 'Allow read-only access'}</button>
          <button className="button button-secondary auth-submit" onClick={() => { void decide('deny'); }}>Decline</button>
          <Link className="auth-link" to={login} replace>Use a different account</Link>
        </>}
        {phase === 'approved' && <p>Approved request <code>{reference}</code></p>}
        {done && <p role="status">{phase !== 'approved' ? 'No access was granted. You can close this tab.' : connect ? `Return to ${product}. It finishes connecting on its own.` : `Return to the ${product} workspace where you started to finish connecting.`}</p>}
        {phase === 'unavailable' && <p role="alert">This request has expired or changed. Start again from the requesting app.</p>}
        {phase === 'signin' && <><p role="alert">Sign in again before sharing account details.</p><Link className="button button-primary" to={login} replace>Sign in again</Link></>}
        {phase === 'retry' && <><p role="alert">We couldn’t load the request. Check your connection.</p><button className="button button-secondary" onClick={() => { setPhase('loading'); }}>Try again</button></>}
        {phase === 'uncertain' && <p role="alert">We couldn’t confirm your decision. Check the connection in {product} before trying again.</p>}
      </div>
    </AuthPageLayout>
  );
}
