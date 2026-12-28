import { Code, ConnectError, createClient, createRouterTransport } from '@connectrpc/connect';
import { RentalService } from '@vrooli/proto-types/compute-manager/v1/rental/rental_pb';
import { afterEach, describe, expect, it, vi } from 'vitest';
import type { Session } from './door.js';
import { createDoor, doorOver, throughDoor, toSession } from './door.js';

const session = (state: string): Session | undefined => toSession({ state });

/** A server that turns the first requests away, and remembers the keys it got. */
function guarded(turnsAway: number, code: Code, renewed: Session | undefined) {
  const keys: string[] = [];
  const transport = createRouterTransport(({ service }) => {
    service(RentalService, {
      applyChange: ({ idempotencyKey }) => {
        keys.push(idempotencyKey);
        if (keys.length <= turnsAway) throw new ConnectError('no', code);
        return { operation: { id: 'op' } };
      },
      reviewChange: () => { throw new ConnectError('no', Code.Unauthenticated); },
    });
  });
  const ask = vi.fn(() => Promise.resolve(renewed));
  const door = doorOver(ask);
  const needed = vi.fn();
  door.onNeeded(needed);
  return { keys, ask, needed, rental: createClient(RentalService, throughDoor(transport, door)) };
}

describe('a change that needs proof', () => {
  it('is sent once more, the very same, after a sign-in that ran out is renewed', async () => {
    const { rental, keys, needed } = guarded(1, Code.Unauthenticated, session('proven'));
    const { operation } = await rental.applyChange({ digest: 'd', idempotencyKey: 'press-1' });
    expect(operation?.id).toBe('op');
    expect(keys).toEqual(['press-1', 'press-1']);
    expect(needed).not.toHaveBeenCalled();
  });

  it('opens the door and sends nothing more when only the person can prove it', async () => {
    const { rental, keys, needed } = guarded(9, Code.Unauthenticated, session('signed_out'));
    await expect(rental.applyChange({ idempotencyKey: 'press-1' })).rejects.toMatchObject({ code: Code.Unauthenticated });
    expect(keys).toHaveLength(1);
    expect(needed).toHaveBeenCalledWith(expect.objectContaining({ state: 'signed_out' }), 'spend');
  });

  it('never goes round in circles when a renewed sign-in is turned away too', async () => {
    const { rental, keys } = guarded(9, Code.Unauthenticated, session('proven'));
    await expect(rental.applyChange({ idempotencyKey: 'press-1' })).rejects.toBeInstanceOf(ConnectError);
    expect(keys).toHaveLength(2);
  });

  it('says it’s the wrong person, and leaves other refusals alone', async () => {
    const wrong = guarded(9, Code.PermissionDenied, session('not_owner'));
    await expect(wrong.rental.applyChange({})).rejects.toBeInstanceOf(ConnectError);
    expect(wrong.needed).toHaveBeenCalledOnce();
    const refused = guarded(9, Code.PermissionDenied, session('proven'));
    await expect(refused.rental.applyChange({})).rejects.toBeInstanceOf(ConnectError);
    expect(refused.needed).not.toHaveBeenCalled();
    expect(refused.keys).toHaveLength(1);
  });

  it('never opens for looking', async () => {
    const { rental, ask, needed } = guarded(0, Code.Unauthenticated, session('signed_out'));
    await expect(rental.reviewChange({})).rejects.toBeInstanceOf(ConnectError);
    expect(ask).not.toHaveBeenCalled();
    expect(needed).not.toHaveBeenCalled();
  });
});

describe('the door at the app’s own address', () => {
  afterEach(() => { vi.unstubAllGlobals(); });
  const answers = (response: () => Promise<Response>) => {
    const fetched = vi.fn(response);
    vi.stubGlobal('fetch', fetched);
    return fetched;
  };

  it('reads the answer whatever the status, and sends the password only in the body', async () => {
    const fetched = answers(() => Promise.resolve(new Response(JSON.stringify({ state: 'signed_out', error: 'too many tries' }), { status: 429 })));
    const answer = await createDoor('https://app.example/').signIn({ email: 'a@example.com', password: 'secret' });
    expect(answer).toMatchObject({ state: 'signed_out', error: 'too many tries' });
    expect(fetched).toHaveBeenCalledWith('https://app.example/api/v1/auth/sign-in', expect.objectContaining({ method: 'POST', body: JSON.stringify({ email: 'a@example.com', password: 'secret' }) }));
  });

  it('renews the proof when it asks who it is, because one lasts only minutes', async () => {
    const asked = answers(() => Promise.resolve(Response.json({ state: 'proven' })));
    expect(await createDoor('/base').session()).toMatchObject({ state: 'proven' });
    expect(asked).toHaveBeenCalledWith('/base/api/v1/auth/session', expect.objectContaining({ method: 'POST', body: '{}' }));
  });

  it('is unavailable when nothing answers, and absent when the server has none', async () => {
    answers(() => Promise.reject(new TypeError('offline')));
    expect(await createDoor().session()).toMatchObject({ state: 'unavailable' });
    answers(() => Promise.resolve(new Response('not found', { status: 404 })));
    expect(await createDoor().session()).toBeUndefined();
  });

  it('treats a state it doesn’t know as signed out', () => {
    expect(session('something_new')?.state).toBe('signed_out');
  });
});
