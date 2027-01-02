import { Lock } from 'lucide-react';
import { useCompute } from './context.js';
import { Button, Note } from './primitives.js';

/** Stands where something is that the server only shows to the person themselves. After the sign-in it is asked for again. */
export function Locked() {
  const { w, openOver } = useCompute();
  return (
    <div className="vc-locked" role="status">
      <Note icon={Lock}><b>{w.door.see.title}</b> {w.door.see.text}</Note>
      <Button look="go" onClick={() => { openOver({ kind: 'sign-in', reason: 'see' }); }}>{w.door.signIn}</Button>
    </div>
  );
}
