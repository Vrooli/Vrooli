import { describe, expect, it } from 'vitest'
import { readWayBack, wayBackHere, wayBackLink, wayBackQuery } from '../../client/way-back.js'

const HERE = 'https://web-console.house.example/agents/claude'
const tunnel = async (app: string): Promise<string> => `https://${app}.house.example`

describe('the way back to the app that sent a person', () => {
  it('reads what the sender wrote', () => {
    expect(readWayBack(`?${wayBackQuery('/keys?x=1', 'vrooli-onboarding')}`)).toEqual({ from: 'vrooli-onboarding', path: '/keys?x=1' })
    expect(readWayBack(`?${wayBackQuery('/apps')}`)).toEqual({ path: '/apps' })
  })

  it.each([
    '', 'keys', '//evil.example/x', '/\\evil.example', '/\t/evil.example', 'https://evil.example', 'javascript:alert(1)',
  ])('reads no way back from %j', (back) => {
    expect(readWayBack(`?${new URLSearchParams({ back }).toString()}`)).toBeUndefined()
    expect(readWayBack(`?${new URLSearchParams({ back, from: 'portal' }).toString()}`)).toBeUndefined()
  })

  it.each(['', '../portal', 'evil.example', 'https://evil.example', 'a/b', 'Portal'])('reads no app from %j', (from) => {
    expect(readWayBack(`?${new URLSearchParams({ from, back: '/' }).toString()}`)).toBeUndefined()
  })

  it.each([
    [tunnel, 'https://rent.house.example/rules?open=1#top'],
    [async () => 'http://localhost:4200', 'http://localhost:4200/rules?open=1#top'],
    [async () => 'https://house.example/base', 'https://house.example/base/rules?open=1#top'],
    [async () => '/apps/rent/proxy/', 'https://web-console.house.example/apps/rent/proxy/rules?open=1#top'],
  ])('puts the path behind the address the app has', async (lookup, link) => {
    await expect(wayBackLink({ from: 'rent', path: '/rules?open=1#top' }, lookup, HERE)).resolves.toBe(link)
  })

  it.each([
    ['no address', async () => undefined],
    ['an empty address', async () => ''],
    ['a lookup that fails', async () => { throw new Error('not open to other devices') }],
    ['an address with a password', async () => 'https://me:secret@rent.house.example'],
    ['an address that is not a web address', async () => 'javascript:alert(1)'],
  ])('has no way back with %s', async (_why, lookup) => {
    await expect(wayBackLink({ from: 'rent', path: '/' }, lookup, HERE)).resolves.toBeUndefined()
  })

  it('cannot climb out of where the app is mounted', async () => {
    await expect(wayBackLink({ from: 'rent', path: '/../other' }, async () => 'https://house.example/apps/rent/', HERE)).resolves.toBeUndefined()
  })

  it('cannot name another host in the path', async () => {
    await expect(wayBackLink({ from: 'rent', path: '//evil.example' }, tunnel, HERE)).resolves.toBeUndefined()
  })

  it.each(['/.//evil.example', '/..//evil.example', '/%2e//evil.example'])('never turns %j into another host', (path) => {
    expect(wayBackHere(path, HERE)).toBeUndefined()
  })

  it('stays on this address without an app, and asks nobody', async () => {
    const nobody = async (): Promise<string> => { throw new Error('asked') }
    await expect(wayBackLink({ path: '/sessions/a?x=1' }, nobody, HERE)).resolves.toBe('/sessions/a?x=1')
    expect(wayBackHere('https://evil.example', HERE)).toBeUndefined()
  })
})
