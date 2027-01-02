import { useQueryClient } from '@tanstack/react-query';
import { useState } from 'react';
import type { SyntheticEvent } from 'react';
import { useCompute } from '../context.js';
import type { SignInReason } from '../context.js';
import type { Session } from '../door.js';
import { Panel, PanelLoading } from '../panel.js';
import { Button, Field, Note } from '../primitives.js';
import { keys, useSession, waitsForSignIn } from '../queries.js';

/** Proves it's the owner, once, over whatever needed it. What was under it stays as it was. */
export function SignInPanel({ reason = 'spend' }: { reason?: SignInReason | undefined }) {
  const { clients, w, close, say } = useCompute();
  const client = useQueryClient();
  const why = w.door[reason];
  const line = (clients.door.everywhere && why.everywhere) || why.text;
  const query = useSession(true);
  const [answer, setAnswer] = useState<Session>();
  const [email, setEmail] = useState('');
  const [password, setPassword] = useState('');
  const [code, setCode] = useState('');
  const [working, setWorking] = useState(false);
  const session = answer ?? query.data;

  if (!session) {
    return query.isPending || query.isFetching ? <PanelLoading title={why.title} />
      : <Panel title={why.title} footer={<Button onClick={() => { void query.refetch(); }}>{w.door.again}</Button>}><p>{w.door.away}</p></Panel>;
  }

  const take = async (ask: () => Promise<Session>, done: string) => {
    if (working) return;
    setWorking(true);
    const next = await ask();
    setWorking(false);
    setPassword('');
    setCode('');
    setAnswer(next);
    if (next.state !== 'proven' || next.error) return;
    client.setQueryData(keys.session, next);
    // What was turned away a moment ago can be asked for now.
    void client.refetchQueries({ predicate: waitsForSignIn });
    // What agents may spend is only told to a person who signed in, and the answer without it is no error.
    void client.invalidateQueries({ queryKey: keys.agents });
    close();
    say(done);
  };
  const { door } = clients;
  const send = (event: SyntheticEvent) => {
    event.preventDefault();
    if (session.state === 'proven') void take(() => door.setPassword(password), session.email ? w.door.didPasswordFor(session.email) : w.door.didPassword);
    else if (session.state === 'no_account') void take(() => door.createAccount({ email, password }), w.door.didSignIn);
    else if (session.state === 'code_needed') void take(() => door.signIn({ email, password, code, challenge: session.challenge }), w.door.didSignIn);
    else void take(() => door.signIn({ email, password }), w.door.didSignIn);
  };
  const retry = () => { setAnswer(undefined); void query.refetch(); };

  if (session.state === 'unavailable') {
    return (
      <Panel title={why.title} footer={<Button look="go" busy={query.isFetching} onClick={retry}>{w.door.again}</Button>}>
        <div role="alert"><p className="vc-big">{w.door.away}</p><p>{session.error || why.away}</p></div>
      </Panel>
    );
  }
  if (session.state === 'proven' && !session.newPassword) {
    return <Panel title={why.title} footer={<Button onClick={close}>{w.common.close}</Button>}><p>{w.door.proven}</p></Panel>;
  }

  const fresh = session.state === 'no_account' || session.state === 'proven';
  const words = session.state === 'proven' ? { title: w.door.newPassword, text: w.door.newPasswordText, act: w.door.newPassword }
    : session.state === 'no_account' ? { title: w.door.make, text: why.make, act: w.door.make }
      : session.state === 'code_needed' ? { title: w.door.codeTitle, text: w.door.codeText, act: w.door.signIn }
        : { title: why.title, text: session.state === 'not_owner' ? w.door.notOwner : line, act: w.door.signIn };
  const ready = session.state === 'code_needed' ? code.trim() !== '' : password !== '' && (session.state === 'proven' || email.trim() !== '');
  return (
    <Panel title={words.title}>
      <form className="vc-door" onSubmit={send}>
        <p>{words.text}</p>
        {session.state === 'code_needed'
          ? <Field key="code" label={w.door.code} value={code} autoComplete="one-time-code" takesFocus onChange={setCode} />
          : (
            <>
              {session.state !== 'proven' && <Field label={w.door.email} type="email" value={email} autoComplete="username" takesFocus onChange={setEmail} />}
              <Field label={fresh ? w.door.choose : w.door.password} type="password" value={password} autoComplete={fresh ? 'new-password' : 'current-password'} takesFocus={session.state === 'proven'} onChange={setPassword} />
            </>
          )}
        {session.error && <div role="alert"><Note hot>{session.error}</Note></div>}
        <Button submit look="go" wide disabled={!ready} busy={working}>{words.act}</Button>
        {session.forgot && <details><summary>{w.door.forgot}</summary><p>{session.forgot}</p></details>}
      </form>
    </Panel>
  );
}
