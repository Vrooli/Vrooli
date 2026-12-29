import type { IncomingHttpHeaders, OutgoingHttpHeader } from 'node:http'

const FRAME_ANCESTORS = /^\s*frame-ancestors(?:\s|$)/i

export function headerList(value: OutgoingHttpHeader | undefined): string[] {
  if (value === undefined) return []
  return Array.isArray(value) ? value.map(String) : [String(value)]
}

/** Policies in a header value; one value may join several with commas. */
export function hasFrameAncestors(value: OutgoingHttpHeader | undefined): boolean {
  return headerList(value).some((policy) => policy.split(/[;,]/).some((directive) => FRAME_ANCESTORS.test(directive)))
}

/**
 * Drop an upstream page's frame rule when a relay serves that page from its
 * own address. The rule names who may frame the upstream's address; the
 * relay's own rule covers the address the browser sees. A page that refuses
 * every frame ('none', DENY) keeps its refusal.
 */
export function withoutAddressFrameRule(headers: IncomingHttpHeaders): IncomingHttpHeaders {
  const result = { ...headers }
  if (String(result['x-frame-options'] ?? '').trim().toUpperCase() !== 'DENY') delete result['x-frame-options']
  const policy = result['content-security-policy']
  if (policy !== undefined) {
    const kept = headerList(policy).flatMap((value) => value.split(',')).map((value) => value.split(';')
      .map((directive) => directive.trim())
      .filter((directive) => directive && (!FRAME_ANCESTORS.test(directive) || /\s'none'$/i.test(directive)))
      .join('; ')).filter(Boolean).join(', ')
    if (kept) result['content-security-policy'] = kept
    else delete result['content-security-policy']
  }
  return result
}
