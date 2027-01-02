import { execFileSync } from 'node:child_process'
import { createPrivateKey, randomBytes, X509Certificate } from 'node:crypto'
import {
  chmodSync,
  existsSync,
  mkdirSync,
  readFileSync,
  renameSync,
  rmSync,
  writeFileSync,
} from 'node:fs'
import { dirname, join } from 'node:path'
import { networkInterfaces, hostname as systemHostname } from 'node:os'

const CA_DAYS = 3650
const LEAF_DAYS = 397
const RENEW_BEFORE_MS = 30 * 24 * 60 * 60 * 1000

function runOpenSsl(args) {
  try {
    return execFileSync('openssl', args, { encoding: 'utf8', stdio: ['ignore', 'pipe', 'pipe'] })
  } catch (error) {
    const detail = typeof error?.stderr === 'string' ? error.stderr.trim() : ''
    throw new Error(`openssl ${args[0]} failed${detail ? `: ${detail}` : ''}`)
  }
}

function temporaryPath(path) {
  return `${path}.${process.pid}.${randomBytes(6).toString('hex')}.tmp`
}

function writePrivate(path, content) {
  writeFileSync(path, content, { mode: 0o600 })
  chmodSync(path, 0o600)
}

function writePublic(path, content) {
  writeFileSync(path, content, { mode: 0o644 })
  chmodSync(path, 0o644)
}

/** Current host identities the LAN certificate must cover for the TV route. */
export function lanTlsIdentities({
  interfaces = networkInterfaces(),
  hostname = systemHostname(),
  configuredHost = '',
} = {}) {
  const ips = new Set(['127.0.0.1'])
  const names = new Set(['localhost'])
  if (hostname) {
    names.add(hostname)
    names.add(`${hostname}.local`)
  }
  for (const entries of Object.values(interfaces)) {
    for (const entry of entries ?? []) {
      if (entry && entry.family === 'IPv4' && !entry.internal && entry.address) ips.add(entry.address)
    }
  }
  const extra = String(configuredHost || '').trim()
  if (extra) {
    if (/^\d{1,3}(?:\.\d{1,3}){3}$/.test(extra)) ips.add(extra)
    else names.add(extra)
  }
  return { ips: [...ips].sort(), names: [...names].sort() }
}

function leafCovers(cert, identities, ca) {
  if (new Date(cert.validTo).getTime() - Date.now() < RENEW_BEFORE_MS) return false
  if (!cert.verify(ca.publicKey)) return false
  for (const ip of identities.ips) if (!cert.checkIP(ip)) return false
  for (const name of identities.names) if (!cert.checkHost(name)) return false
  return true
}

function leafMatchesKey(cert, keyPath) {
  try {
    return cert.checkPrivateKey(createPrivateKey(readFileSync(keyPath)))
  } catch {
    return false
  }
}

function caUsable(ca) {
  return new Date(ca.validTo).getTime() - Date.now() > RENEW_BEFORE_MS && ca.ca === true
}

function createCa(caCertPath, caKeyPath) {
  const certTmp = temporaryPath(caCertPath)
  const keyTmp = temporaryPath(caKeyPath)
  try {
    runOpenSsl([
      'req', '-x509', '-newkey', 'rsa:3072', '-sha256', '-days', String(CA_DAYS), '-nodes',
      '-keyout', keyTmp, '-out', certTmp,
      '-subj', '/CN=Vrooli Portal LAN CA',
      '-addext', 'basicConstraints=critical,CA:TRUE,pathlen:0',
      '-addext', 'keyUsage=critical,keyCertSign,cRLSign',
      '-addext', 'subjectKeyIdentifier=hash',
    ])
    writePrivate(caKeyPath, readFileSync(keyTmp))
    writePublic(caCertPath, readFileSync(certTmp))
  } finally {
    for (const path of [certTmp, keyTmp]) rmSync(path, { force: true })
  }
}

function createLeaf(certPath, keyPath, caCertPath, caKeyPath, identities) {
  const certTmp = temporaryPath(certPath)
  const keyTmp = temporaryPath(keyPath)
  const csrTmp = temporaryPath(join(dirname(certPath), 'leaf.csr'))
  const configTmp = temporaryPath(join(dirname(certPath), 'leaf.cnf'))
  const san = [
    ...identities.ips.map(ip => `IP:${ip}`),
    ...identities.names.map(name => `DNS:${name}`),
  ].join(',')
  const config = [
    '[req]',
    'distinguished_name = dn',
    'prompt = no',
    '[dn]',
    'CN = Vrooli Portal LAN',
    '[v3]',
    'basicConstraints = critical,CA:FALSE',
    'keyUsage = critical,digitalSignature,keyEncipherment',
    'extendedKeyUsage = serverAuth',
    `subjectAltName = ${san}`,
    '',
  ].join('\n')
  try {
    writeFileSync(configTmp, config, { mode: 0o600 })
    runOpenSsl([
      'req', '-new', '-newkey', 'rsa:2048', '-sha256', '-nodes',
      '-keyout', keyTmp, '-out', csrTmp, '-config', configTmp,
    ])
    runOpenSsl([
      'x509', '-req', '-in', csrTmp, '-days', String(LEAF_DAYS), '-sha256',
      '-CA', caCertPath, '-CAkey', caKeyPath,
      '-set_serial', `0x${randomBytes(16).toString('hex')}`,
      '-extfile', configTmp, '-extensions', 'v3', '-out', certTmp,
    ])
    writePrivate(keyPath, readFileSync(keyTmp))
    writePublic(certPath, readFileSync(certTmp))
  } finally {
    for (const path of [certTmp, keyTmp, csrTmp, configTmp]) rmSync(path, { force: true })
  }
}

/**
 * Ensures the private LAN CA and server leaf exist, match this host's current
 * LAN addresses, and are not nearing expiry. The CA is created once and reused
 * so the public trust anchor shipped in the TV app stays stable while the leaf
 * can rotate freely.
 */
export function ensureLocalTls({
  certPath,
  keyPath,
  caCertPath,
  caKeyPath,
  configuredHost = '',
  interfaces = networkInterfaces(),
  hostname = systemHostname(),
} = {}) {
  if (!certPath || !keyPath) throw new Error('Portal LAN TLS requires certificate and key paths')
  if (!caCertPath || !caKeyPath) throw new Error('Portal LAN TLS requires CA certificate and key paths')
  mkdirSync(dirname(certPath), { recursive: true, mode: 0o700 })
  mkdirSync(dirname(caCertPath), { recursive: true, mode: 0o700 })
  for (const directory of new Set([dirname(certPath), dirname(caCertPath)])) chmodSync(directory, 0o700)

  const hasCaCert = existsSync(caCertPath)
  const hasCaKey = existsSync(caKeyPath)
  let rotatedCa = false
  if (!hasCaCert && !hasCaKey) {
    createCa(caCertPath, caKeyPath)
    rotatedCa = true
  } else if (hasCaCert !== hasCaKey) {
    throw new Error('Portal LAN CA has a certificate without its private key; refusing to generate a new trust anchor')
  }
  const ca = new X509Certificate(readFileSync(caCertPath))
  if (!caUsable(ca)) {
    throw new Error('Portal LAN CA is expired or expires soon; provision a new CA and rebuild the TV app trust store')
  }
  const identities = lanTlsIdentities({ interfaces, hostname, configuredHost })

  let rotatedLeaf = false
  let usableLeaf = false
  if (existsSync(certPath) && existsSync(keyPath)) {
    try {
      const cert = new X509Certificate(readFileSync(certPath))
      usableLeaf = leafCovers(cert, identities, ca) && leafMatchesKey(cert, keyPath)
    } catch {
      usableLeaf = false
    }
  }
  if (!usableLeaf) {
    createLeaf(certPath, keyPath, caCertPath, caKeyPath, identities)
    rotatedLeaf = true
  }
  return {
    certPath,
    keyPath,
    caCertPath,
    caKeyPath,
    identities,
    rotatedCa,
    rotatedLeaf,
  }
}

export function ensureLocalTlsFromEnv(env = process.env, options = {}) {
  const certPath = env.PORTAL_TLS_CERT_FILE
  const keyPath = env.PORTAL_TLS_KEY_FILE
  if (!certPath && !keyPath) return null
  if (!certPath || !keyPath) throw new Error('Portal TLS requires both certificate and key files')
  const directory = dirname(certPath)
  const caCertPath = env.PORTAL_LAN_CA_CERT_FILE || join(directory, 'portal-lan-ca.crt')
  const caKeyPath = env.PORTAL_LAN_CA_KEY_FILE || join(directory, 'portal-lan-ca.key')
  return ensureLocalTls({
    certPath,
    keyPath,
    caCertPath,
    caKeyPath,
    configuredHost: env.PORTAL_HOME_HOST || '',
    ...options,
  })
}
