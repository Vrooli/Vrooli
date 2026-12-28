function localOrigin(value) {
  try {
    const url = new URL(value);
    return url.origin === value && url.protocol === 'http:' && ['localhost', '127.0.0.1'].includes(url.hostname);
  } catch { return false; }
}

function validBridgeSocket(raw, origin) {
  try {
    const url = new URL(raw);
    const tickets = url.searchParams.getAll('ticket');
    return !url.username && !url.password && !raw.includes('#') &&
      url.origin === origin.replace(/^http/, 'ws') && url.pathname === '/api/v1/browser/bridge/socket' &&
      Array.from(url.searchParams).length === 1 && tickets.length === 1 && tickets[0].length > 0;
  } catch { return false; }
}

function pageAddress(raw) {
  if (typeof raw !== 'string' || raw.length > 8192) return;
  try {
    const url = new URL(raw);
    if (['http:', 'https:'].includes(url.protocol) && !url.username && !url.password) return url;
  } catch { /* Invalid or restricted Chrome page. */ }
}

// OAuth callbacks can appear briefly in the same approved tab. Keep their
// full addresses in Chrome, including a token inside a client-side route.
function credentialAddress(raw) {
  const url = pageAddress(raw);
  if (!url) return true;
  const privateKey = /^(?:code|authorization[_-]?code|(?:client[_-]?)?secret|password|passcode|(?:access|refresh|id|auth|session|oauth)?[_-]?token|api[_-]?key)$/i;
  const containsCredential = parameters => {
    for (const [key, value] of parameters) if (value && privateKey.test(key)) return true;
    return false;
  };
  if (containsCredential(url.searchParams)) return true;
  const fragment = url.hash.slice(1);
  return Boolean(fragment) && (containsCredential(new URLSearchParams(fragment)) ||
    (fragment.includes('?') && containsCredential(new URLSearchParams(fragment.slice(fragment.indexOf('?') + 1)))));
}

const privateAddressNotice = 'Invalid selected tab. Finish sign-in in Chrome, then share a page without credentials in the address.';

function isAllowed(profile, raw) {
  const candidate = pageAddress(raw);
  const deny = profile?.url_deny ?? [];
  const allow = profile?.url_allow;
  if (!candidate || !Array.isArray(deny) || !Array.isArray(allow)) return false;
  if (deny.some(pattern => typeof pattern !== 'string' || matches(pattern, candidate))) return false;
  return allow.some(pattern => typeof pattern === 'string' && matches(pattern, candidate));
}

function matches(pattern, candidate) {
  const rule = /^(https?):\/\/([^/]+)(\/.*)?$/i.exec(pattern.trim());
  if (!rule || `${rule[1].toLowerCase()}:` !== candidate.protocol) return false;
  if (rule[2] === "*" && (!rule[3] || rule[3] === "/*")) return true;
  // Match Device Control origin rules, including explicit ports and scheme-wide grants.
  let allowed;
  try { allowed = new URL(pattern.trim()); } catch { return false; }
  const hostPattern = allowed.hostname.toLowerCase();
  if ((hostPattern !== '*' || /:\d+$/.test(rule[2])) && allowed.port !== candidate.port) return false;
  const host = candidate.hostname.toLowerCase();
  if (hostPattern.startsWith('*.')) {
    const suffix = hostPattern.slice(1);
    if (!host.endsWith(suffix) || host === suffix.slice(1)) return false;
  } else if (hostPattern !== '*' && host !== hostPattern) return false;
  const path = rule[3] || '/*';
  if (path === '/*') return true;
  return candidate.pathname.startsWith(path.endsWith('*') ? path.slice(0, -1) : path);
}

function isLocalOrConfiguredOrigin(raw) {
  try {
    const value = new URL(raw);
    if (raw !== value.origin || value.username || value.password) return false;
    return value.protocol === 'https:' || (value.protocol === 'http:' && ['localhost', '127.0.0.1', '[::1]'].includes(value.hostname));
  } catch { return false; }
}

// Chrome serializes injected functions without their enclosing scope. Pass the
// same data to the recorder, input probe and observation probe at each boundary.
const fieldPolicy = {
  markers: '[data-private],[data-sensitive],[data-vrooli-private]',
  selectors: 'input[type="password" i],input[type="file" i],[autocomplete*="password" i],[autocomplete~="one-time-code" i],[autocomplete*="cc-" i]',
  attributes: ['id', 'name', 'autocomplete', 'aria-label', 'aria-description', 'placeholder', 'title'],
  label: [
    /password|passphrase|passcode|secret|token|api[-_\s]?key|one[-_\s]?time/,
    /(?:verification|security|authentication|auth|recovery|backup|2fa|mfa)[-_\s]?code/,
    /(?:^|[^a-z])(?:pin|otp|cv[cv]2?|csc|ssn)(?:$|[^a-z])|credit[-_\s]?card|card[-_\s]?(number|code)|\bcc-/,
    /パスワード|パスコード|暗証番号|認証コード|確認コード|シークレット|API\s*キー|クレジットカード/,
    /كلمة\s*(?:المرور|السر)|رمز\s*(?:التحقق|المصادقة|الأمان|المرور)|مفتاح\s*(?:API|واجهة)|الرقم\s*السري/,
  ].map(pattern => pattern.source).join('|'),
};

// The operator's standing "allow agents to open their own tabs" opt-in creates
// a dedicated real-Chrome tab for this run. That grant covers ordinary sign-in
// controls, including password and one-time-code fields, without returning
// field values or weakening redaction for shared personal tabs.
const agentFieldPolicy = {
  ...fieldPolicy,
  markers: fieldPolicy.markers + ',[data-vrooli-never]',
  selectors: 'input[type="file" i]',
  label: '(?!)',
  allowNewTargets: true,
  allowSensitiveFields: true,
};

function fieldPolicyFor(lease) {
  return lease?.agentTab ? agentFieldPolicy : fieldPolicy;
}
