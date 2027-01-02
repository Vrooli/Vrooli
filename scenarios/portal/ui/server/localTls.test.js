import { mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { X509Certificate } from 'node:crypto'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { afterEach, describe, expect, it } from 'vitest'
import { ensureLocalTls, ensureLocalTlsFromEnv } from './localTls.js'

const directories = []

function paths() {
  const directory = mkdtempSync(join(tmpdir(), 'portal-lan-tls-'))
  directories.push(directory)
  return {
    certPath: join(directory, 'portal-lan.crt'),
    keyPath: join(directory, 'portal-lan.key'),
    caCertPath: join(directory, 'portal-lan-ca.crt'),
    caKeyPath: join(directory, 'portal-lan-ca.key'),
  }
}

const interfaces = addresses => ({
  lo: [{ address: '127.0.0.1', family: 'IPv4', internal: true }],
  lan: addresses.map(address => ({ address, family: 'IPv4', internal: false })),
})

afterEach(() => {
  while (directories.length) rmSync(directories.pop(), { recursive: true, force: true })
})

describe('Portal LAN TLS provisioning', () => {
  it('creates a private CA and leaf covering current LAN addresses and reuses them', () => {
    const files = paths()
    const first = ensureLocalTls({
      ...files,
      hostname: 'portal-host',
      interfaces: interfaces(['192.168.1.25']),
    })
    expect(first.rotatedCa).toBe(true)
    expect(first.rotatedLeaf).toBe(true)
    const leaf = new X509Certificate(readFileSync(files.certPath))
    const ca = new X509Certificate(readFileSync(files.caCertPath))
    expect(leaf.verify(ca.publicKey)).toBe(true)
    expect(leaf.checkIP('192.168.1.25')).toBeTruthy()
    expect(leaf.checkIP('127.0.0.1')).toBeTruthy()
    expect(leaf.checkHost('localhost')).toBeTruthy()
    expect(leaf.checkHost('portal-host.local')).toBeTruthy()
    expect(leaf.ca).toBe(false)
    expect(ca.ca).toBe(true)

    const second = ensureLocalTls({
      ...files,
      hostname: 'portal-host',
      interfaces: interfaces(['192.168.1.25']),
    })
    expect(second.rotatedCa).toBe(false)
    expect(second.rotatedLeaf).toBe(false)
  })

  it('rotates only the leaf when the LAN address changes, preserving app trust', () => {
    const files = paths()
    ensureLocalTls({ ...files, hostname: 'portal-host', interfaces: interfaces(['192.168.1.25']) })
    const caBefore = readFileSync(files.caCertPath, 'utf8')
    const leafBefore = readFileSync(files.certPath, 'utf8')
    const next = ensureLocalTls({ ...files, hostname: 'portal-host', interfaces: interfaces(['192.168.1.44']) })
    expect(next.rotatedCa).toBe(false)
    expect(next.rotatedLeaf).toBe(true)
    expect(readFileSync(files.caCertPath, 'utf8')).toBe(caBefore)
    expect(readFileSync(files.certPath, 'utf8')).not.toBe(leafBefore)
    const leaf = new X509Certificate(readFileSync(files.certPath))
    expect(leaf.checkIP('192.168.1.44')).toBeTruthy()
    expect(leaf.checkIP('192.168.1.25')).toBeUndefined()
  })

  it('fails closed when the CA private key is missing instead of silently replacing trust', () => {
    const files = paths()
    ensureLocalTls({ ...files, hostname: 'portal-host', interfaces: interfaces(['192.168.1.25']) })
    rmSync(files.caKeyPath)
    expect(() => ensureLocalTls({ ...files, hostname: 'portal-host', interfaces: interfaces(['192.168.1.25']) }))
      .toThrow('certificate without its private key')
  })

  it('derives CA paths from the certificate directory and returns null when TLS is not configured', () => {
    const files = paths()
    expect(ensureLocalTlsFromEnv({})).toBeNull()
    const result = ensureLocalTlsFromEnv({
      PORTAL_TLS_CERT_FILE: files.certPath,
      PORTAL_TLS_KEY_FILE: files.keyPath,
    }, { hostname: 'portal-host', interfaces: interfaces(['192.168.1.25']) })
    expect(result.caCertPath).toBe(files.caCertPath)
    expect(result.caKeyPath).toBe(files.caKeyPath)
  })
})
