import { readFileSync, writeFileSync } from 'node:fs'
import { resolve } from 'node:path'

// Keep the public LAN CA trust anchor in the Android source aligned with the
// host's scenario-local CA. Only the public certificate is copied; the CA
// private key remains in scenario data and is never part of the app source.
const source = process.env.PORTAL_LAN_CA_CERT_FILE
  || resolve(process.cwd(), '../data/tls/portal-lan-ca.crt')
const target = process.env.PORTAL_LAN_ANDROID_CA_FILE
  || resolve(process.cwd(), '../android-tv/app/src/main/res/raw/portal_lan_ca.pem')
const certificate = readFileSync(source, 'utf8')
if (!certificate.includes('-----BEGIN CERTIFICATE-----') || !certificate.includes('-----END CERTIFICATE-----')) {
  throw new Error(`Expected a PEM certificate at ${source}`)
}
writeFileSync(target, certificate, 'utf8')
console.log(`Synced public Portal LAN CA to ${target}`)
