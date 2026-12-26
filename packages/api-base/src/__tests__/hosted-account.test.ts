// @vitest-environment jsdom
import { afterEach, expect, it, vi } from 'vitest';
import { createHostedAccount } from '../client/hosted-account.js';

afterEach(() => { vi.unstubAllGlobals(); vi.restoreAllMocks(); });

it('accepts only an explicit boolean supporter receipt from the owner summary', async () => {
  const fetch = vi.fn()
    .mockResolvedValueOnce(Response.json({
      status: 'connected', expires_at: new Date(Date.now() + 3600000).toISOString(),
      summary: {plan_tier: 'free', subscription_state: 'SUBSCRIPTION_STATE_INACTIVE', supporter: true},
    }))
    .mockResolvedValueOnce(Response.json({
      status: 'connected', expires_at: new Date(Date.now() + 3600000).toISOString(),
      summary: {plan_tier: 'free', subscription_state: 'SUBSCRIPTION_STATE_INACTIVE', supporter: 'true'},
    }));
  vi.stubGlobal('fetch', fetch);
  const controller = createHostedAccount('/api/v1/auth/hosted/account', 'prompt-manager');
  const stop = controller.subscribe(() => {});
  try {
    await vi.waitFor(() => expect(controller.getSnapshot().view?.status).toBe('connected'));
    expect(controller.getSnapshot().view).toMatchObject({supporter: true});
    await controller.run('resume');
    expect(controller.getSnapshot().view).toMatchObject({supporter: false});
  } finally { stop(); }
});

it('clears the account on foreground revalidation and discards the last subscriber’s outstanding response', async () => {
  let deliver!: (response: Response) => void;
  const connected = () => Response.json({
    status: 'connected', expires_at: new Date(Date.now() + 3600000).toISOString(),
    summary: {plan_tier: 'Pro', subscription_state: 'SUBSCRIPTION_STATE_ACTIVE'},
  });
  const fetch = vi.fn().mockResolvedValueOnce(connected())
    .mockImplementationOnce(() => new Promise<Response>(resolve => { deliver = resolve; }));
  vi.stubGlobal('fetch', fetch);
  const controller = createHostedAccount('/api/v1/auth/hosted/account', 'vega');
  const stop = controller.subscribe(() => {});
  await vi.waitFor(() => expect(controller.getSnapshot().view?.status).toBe('connected'));
  window.dispatchEvent(new Event('focus'));
  expect(controller.getSnapshot().view).toBeUndefined();
  expect(fetch).toHaveBeenCalledTimes(2);
  stop();
  expect(fetch.mock.calls[1][1].signal.aborted).toBe(true);
  deliver(connected());
  await new Promise(resolve => setTimeout(resolve, 0));
  expect(controller.getSnapshot()).toEqual({});
  window.dispatchEvent(new Event('focus'));
  expect(fetch).toHaveBeenCalledTimes(2);
});

it('rechecks the live owner after a backgrounded read even when the old response arrives last', async () => {
  const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(false);
  let complete!: (response: Response) => void;
  const fetch = vi.fn().mockImplementationOnce(() => new Promise<Response>(resolve => { complete = resolve; }))
    .mockResolvedValueOnce(Response.json({status: 'disconnected'}));
  vi.stubGlobal('fetch', fetch);
  const controller = createHostedAccount('/account', 'workspace');
  const stop = controller.subscribe(() => {});
  try {
    hidden.mockReturnValue(true);
    document.dispatchEvent(new Event('visibilitychange'));
    hidden.mockReturnValue(false);
    document.dispatchEvent(new Event('visibilitychange'));
    expect(fetch).toHaveBeenCalledTimes(2);
    expect(fetch.mock.calls[0][1].signal.aborted).toBe(true);
    await vi.waitFor(() => expect(controller.getSnapshot().view?.status).toBe('disconnected'));
    complete(Response.json({status:'connected', expires_at:new Date(Date.now()+60000).toISOString(),
      summary:{plan_tier:'Old plan',subscription_state:'SUBSCRIPTION_STATE_ACTIVE'}}));
    await new Promise(resolve => setTimeout(resolve, 0));
    expect(controller.getSnapshot()).toEqual({view:{status:'disconnected'}});
  } finally { stop(); }
});

it.each([true, false])('rechecks ownership when begin crosses a background transition (returns hidden: %s)', async stillHidden => {
  const hidden = vi.spyOn(document, 'hidden', 'get').mockReturnValue(false);
  let complete!: (response: Response) => void;
  const fetch = vi.fn().mockResolvedValueOnce(Response.json({status: 'disconnected'}))
    .mockImplementationOnce(() => new Promise<Response>(resolve => { complete = resolve; }))
    .mockResolvedValueOnce(Response.json({status: 'disconnected'}));
  vi.stubGlobal('fetch', fetch);
  const controller = createHostedAccount('/account', 'workspace');
  const published: string[] = [];
  const stop = controller.subscribe(() => published.push(controller.getSnapshot().view?.status ?? ''));
  function visibility(value: boolean) {
    hidden.mockReturnValue(value);
    document.dispatchEvent(new Event('visibilitychange'));
  }
  try {
    await vi.waitFor(() => expect(controller.getSnapshot().view?.status).toBe('disconnected'));
    const begin = controller.run('begin');
    visibility(true);
    if (!stillHidden) visibility(false);
    expect(fetch.mock.calls[1][1].signal.aborted).toBe(false);
    complete(Response.json({status: 'pending', expires_at: new Date(Date.now()+60000).toISOString(),
      approval_url: 'https://example.invalid/auth/hosted#' + 'a'.repeat(43)}));
    await begin;
    expect(published).not.toContain('pending');
    if (stillHidden) {
      expect(fetch).toHaveBeenCalledTimes(2);
      visibility(false);
    }
    await vi.waitFor(() => expect(controller.getSnapshot().view?.status).toBe('disconnected'));
    expect(fetch.mock.calls.map(([, init]) => JSON.parse(init.body).action)).toEqual(['resume', 'begin', 'resume']);
  } finally { stop(); }
});

it('invalidates a sibling view on disconnect and rejects an older resume response', async () => {
  const channels = new Set<Channel>();
  class Channel {
    onmessage?: (event: {data: unknown}) => void;
    constructor() { channels.add(this); }
    postMessage(data: unknown) {
      expect(data).toBe('disconnect');
      for (const peer of channels) if (peer !== this) peer.onmessage?.({data});
    }
    close() { channels.delete(this); }
  }
  vi.stubGlobal('BroadcastChannel', Channel);
  const connected = () => Response.json({
    status: 'connected', expires_at: new Date(Date.now() + 3600000).toISOString(),
    summary: {plan_tier: 'Pro', subscription_state: 'SUBSCRIPTION_STATE_ACTIVE'},
  });
  let deliver!: (response: Response) => void;
  const fetch = vi.fn().mockResolvedValueOnce(connected()).mockResolvedValueOnce(connected())
    .mockImplementationOnce(() => new Promise<Response>(resolve => { deliver = resolve; }))
    .mockResolvedValueOnce(Response.json({status: 'disconnected'}))
    .mockResolvedValueOnce(Response.json({status: 'disconnected'}));
  vi.stubGlobal('fetch', fetch);
  const [left, right] = [1, 2].map(() => createHostedAccount('/account', 'live'));
  const stops = [left, right].map(account => account.subscribe(() => {}));
  try {
    await vi.waitFor(() => expect(right.getSnapshot().view?.status).toBe('connected'));
    const stale = right.run('resume');
    await left.run('disconnect');
    expect(fetch.mock.calls[2][1].signal.aborted).toBe(true);
    deliver(connected());
    await stale;
    await vi.waitFor(() => expect(right.getSnapshot().view?.status).toBe('disconnected'));
    expect(JSON.parse(fetch.mock.calls[4][1].body)).toEqual({workspace:'live', action:'resume'});
  } finally {
    stops.forEach(stop => stop());
  }
  expect(channels.size).toBe(0);
});
