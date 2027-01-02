import { describe, expect, it, vi } from 'vitest'
import { resolveRouterBasename } from '../../index.js'
import { resolveRouterBasename as resolveClientRouterBasename } from '../../client/router-basename.js'
import { mockWindow } from '../helpers/mock-window.js'
import { mockProxyInfo } from '../helpers/test-utils.js'

function documentWithBases(...hrefs: Array<string | null>): Document {
  const doc = document.implementation.createHTMLDocument('preview')
  for (const href of hrefs) {
    const base = doc.createElement('base')
    if (href !== null) {
      base.setAttribute('href', href)
    }
    doc.head.appendChild(base)
  }
  return doc
}

function previewWindow(
  href: string | null,
  pathname = '/_local/3000/opaque_segment/',
  options: { origin?: string; document?: Document | null } = {}
) {
  const origin = options.origin ?? 'http://127.0.0.1:3000'
  const parsed = new URL(origin)
  return mockWindow({
    hostname: parsed.hostname,
    origin: parsed.origin,
    pathname,
    protocol: parsed.protocol,
    port: parsed.port,
    host: parsed.host,
    globals: {
      document: options.document === null ? undefined : options.document ?? documentWithBases(href),
    },
  })
}

describe('resolveRouterBasename', () => {
  it('is exported from the client and package main entry', () => {
    expect(resolveRouterBasename).toBe(resolveClientRouterBasename)
  })

  it('uses regular proxy primary.path semantics and removes a trailing slash', () => {
    const win = previewWindow('/_local/3000/opaque_segment/', '/apps/demo/proxy/page', {
      document: documentWithBases('/_local/3000/opaque_segment/'),
    })
    win.__VROOLI_PROXY_INFO__ = mockProxyInfo({ primary: { path: '/apps/demo/proxy/' } })

    expect(resolveRouterBasename(win)).toBe('/apps/demo/proxy')
  })

  it('uses the primary path even when proxy metadata has no base element', () => {
    const win = mockWindow({
      globals: {
        __CUSTOM_PROXY__: mockProxyInfo({ primary: { path: '/apps/custom/proxy' } }),
      },
    })

    expect(resolveRouterBasename(win, ['__CUSTOM_PROXY__'])).toBe('/apps/custom/proxy')
    expect(resolveRouterBasename({ windowObject: win, proxyGlobalNames: ['__CUSTOM_PROXY__'] })).toBe('/apps/custom/proxy')
  })

  it('returns root for a root proxy path', () => {
    const win = mockWindow({
      globals: { __VROOLI_PROXY_INFO__: mockProxyInfo({ primary: { path: '/' } }) },
    })
    expect(resolveRouterBasename(win)).toBe('/')
  })

  it('resolves an injected local preview base without the trailing slash', () => {
    expect(resolveRouterBasename(previewWindow('/_local/3000/opaque_segment/'))).toBe('/_local/3000/opaque_segment')
    expect(
      resolveRouterBasename(previewWindow('/_local/3000/opaque_segment/', '/_local/3000/opaque_segment/task/run'))
    ).toBe('/_local/3000/opaque_segment')
  })

  it('resolves an ipv6 local preview base', () => {
    expect(
      resolveRouterBasename(previewWindow('/_local/ipv6/3000/opaque_segment/', '/_local/ipv6/3000/opaque_segment/'))
    ).toBe('/_local/ipv6/3000/opaque_segment')
    expect(
      resolveRouterBasename(previewWindow('/_local/ipv6/3000/opaque_segment/', '/_local/ipv6/3000/opaque_segment/task/run'))
    ).toBe('/_local/ipv6/3000/opaque_segment')
  })

  it('does not depend on a capability token format', () => {
    expect(resolveRouterBasename(previewWindow('/_local/4321/a.b-c_d~9/', '/_local/4321/a.b-c_d~9/'))).toBe('/_local/4321/a.b-c_d~9')
  })

  it('reads the explicit base element instead of document.baseURI', () => {
    const win = previewWindow('/_local/3000/opaque_segment/')
    expect(win.document).toBeDefined()
    expect((win.document as Document).baseURI).not.toContain('/_local/3000/opaque_segment/')
    expect(resolveRouterBasename(win)).toBe('/_local/3000/opaque_segment')

    const standalone = previewWindow(null)
    expect(resolveRouterBasename(standalone)).toBe('/')
  })

  it('accepts an identical mount declared by both preview and upstream', () => {
    const base = '/_local/3000/opaque_segment/'
    const win = previewWindow(base, base + 'groceries', { document: documentWithBases(base, base) })
    expect(resolveRouterBasename(win)).toBe('/_local/3000/opaque_segment')
  })

  it('falls back to root when standalone, unavailable, or ambiguous', () => {
    expect(resolveRouterBasename(mockWindow())).toBe('/')
    expect(resolveRouterBasename(previewWindow('/_local/3000/opaque_segment/', '/', { document: null }))).toBe('/')
    expect(resolveRouterBasename({} as never)).toBe('/')
    expect(resolveRouterBasename(previewWindow(null, '/', {
      document: documentWithBases('/_local/3000/one/', '/_local/3000/two/'),
    }))).toBe('/')
  })

  it.each([
    '/_local/0/opaque/',
    '/_local/65536/opaque/',
    '/_local/03000/opaque/',
    '/_local/abc/opaque/',
    '/_local/3000/opaque',
    '/_local/3000/opaque/extra/',
    '/_local/3000//',
    '/_local/3000/../escape/',
    '/_local/3000/./escape/',
    '/_local/3000/%2e%2e/',
    '/_local/3000/opaque%2fsegment/',
    '/_local/3000/opaque%5csegment/',
    '/_local/3000//opaque/',
    '/_local/IPV6/3000/opaque/',
    '/_local/3000/opaque/?view=1',
    '/_local/3000/opaque/#route',
    'https://evil.example/_local/3000/opaque/',
    '//evil.example/_local/3000/opaque/',
    'https://user@127.0.0.1:3000/_local/3000/opaque/',
    'javascript:alert(1)',
    '/other/3000/opaque/',
    '/_local/3000/opaque/ ',
    '/_local/3000/opaque/\\',
  ])('rejects unusable base href %j', (href) => {
    expect(resolveRouterBasename(previewWindow(href))).toBe('/')
  })

  it.each([
    '/',
    '/other',
    '/_local/3000/opaque_segment2/',
    '/_local/3000/opaque_segment/../outside',
    '/_local/3000/opaque_segment/%2e%2e/outside',
    '/_local/3000/opaque_segment/%2foutside',
  ])('rejects a current location outside the base boundary %j', (pathname) => {
    expect(resolveRouterBasename(previewWindow('/_local/3000/opaque_segment/', pathname))).toBe('/')
  })

  it('falls back when the current location origin is unavailable or unusable', () => {
    const doc = documentWithBases('/_local/3000/opaque_segment/')
    expect(resolveRouterBasename(mockWindow({
      origin: 'null',
      pathname: '/_local/3000/opaque_segment/',
      globals: { document: doc },
    }))).toBe('/')
  })

  it('never logs the resolved path or capability', () => {
    const log = vi.spyOn(console, 'log').mockImplementation(() => {})
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    const error = vi.spyOn(console, 'error').mockImplementation(() => {})
    expect(resolveRouterBasename(previewWindow('/_local/3000/opaque_segment/'))).toBe('/_local/3000/opaque_segment')
    expect(log).not.toHaveBeenCalled()
    expect(warn).not.toHaveBeenCalled()
    expect(error).not.toHaveBeenCalled()
    log.mockRestore()
    warn.mockRestore()
    error.mockRestore()
  })
})
