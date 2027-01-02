import { ActionButton } from '../components/ActionButton';
import { gate } from './gate';
import './SignInNotice.css';

/** Stays on the page while something on it waits for a sign-in. */
export function SignInNotice({ partly = false }: { partly?: boolean }) {
  return (
    <div className="sign-in-notice" role="status" data-partly={partly || undefined}>
      <div>
        <p className="sign-in-notice__title">{partly ? 'Sign in to see the rest' : 'Sign in to see this'}</p>
        <p className="sign-in-notice__why">You’re not on this computer, so it needs to know it’s you.</p>
      </div>
      <ActionButton type="button" variant="primary" onClick={() => { gate.offer('see'); }}>Sign in</ActionButton>
    </div>
  );
}
