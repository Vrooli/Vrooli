import { describe, expect, it, vi } from 'vitest'
import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { FRAME_CONTENT_SECURITY_POLICY, frameSecurityHeaders } from '../../server/frameSecurityHeaders.js'

describe('frame host response boundary', () => {
  it('applies enforceable response headers without granting cross-origin access', () => {
    const headers = new Map<string, string>()
    const response = { setHeader: (name: string, value: string) => headers.set(name, value) }
    const next = vi.fn()
    frameSecurityHeaders({}, response, next)

    expect(next).toHaveBeenCalledOnce()
    expect(headers.get('Content-Security-Policy')).toBe(FRAME_CONTENT_SECURITY_POLICY)
    expect(FRAME_CONTENT_SECURITY_POLICY).toContain("frame-ancestors 'none'")
    expect(FRAME_CONTENT_SECURITY_POLICY).toContain("connect-src 'none'")
    expect(FRAME_CONTENT_SECURITY_POLICY).toContain("worker-src 'self'")
    expect(headers.get('Referrer-Policy')).toBe('no-referrer')
    expect(headers.get('Cross-Origin-Resource-Policy')).toBe('same-origin')
    expect(headers.get('X-Content-Type-Options')).toBe('nosniff')
    expect(headers.get('Permissions-Policy')).toBe('camera=(), microphone=(), geolocation=()')
    expect([...headers.keys()].some((key) => key.toLowerCase().startsWith('access-control-'))).toBe(false)
  })

  it('mounts the response boundary before Portal static assets are served', () => {
    const serverSource = readFileSync(resolve(process.cwd(), 'server.js'), 'utf8')
    expect(serverSource).toContain("expressApp.use('/frame', frameSecurityHeaders)")
  })
})
