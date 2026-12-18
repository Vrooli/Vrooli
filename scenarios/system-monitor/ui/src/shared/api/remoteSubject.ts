// The selected machine is the subject of every machine-scoped API read. The
// machine is URL state, so keeping its relay identity in one module lets API
// helpers carry node + binding without threading props through every feature.
export interface RemoteSubject {
  node: string;
  binding?: string;
}

let activeSubject: RemoteSubject | undefined;

export function setRemoteSubject(subject?: RemoteSubject): void {
  activeSubject = subject?.node ? { node: subject.node, ...(subject.binding ? { binding: subject.binding } : {}) } : undefined;
}

export function resetRemoteSubject(): void {
  activeSubject = undefined;
}

export function activeRemoteSubject(): RemoteSubject | undefined {
  return activeSubject ? { ...activeSubject } : undefined;
}

// Reads that describe the selected host. Fleet, machine lifecycle, local
// settings, and maintenance stay local to the control plane.
const REMOTE_SCOPED_PREFIXES = [
  '/metrics/',
  '/alerts',
  '/investigations',
  '/reports',
  '/capacity/',
  '/logs',
  '/forensics',
];

// These calls coordinate multiple machines or sample the control plane host,
// so they must not be redirected to the selected remote machine.
const LOCAL_ONLY_PATHS = [
  '/capacity/check-remote-job-fit',
];

function isRemoteScoped(path: string): boolean {
  const rawPathname = path.split(/[?#]/, 1)[0] ?? '';
  // Build/test helpers use both API-relative (/capacity/usage) and full
  // /api/v1/capacity/usage paths for the same identifier.
  const pathname = rawPathname.startsWith('/api/v1/') ? rawPathname.slice('/api/v1'.length) : rawPathname;
  if (LOCAL_ONLY_PATHS.some(prefix => pathname === prefix || pathname.startsWith(prefix + '/'))) return false;
  return REMOTE_SCOPED_PREFIXES.some(prefix => pathname === prefix.replace(/\/$/, '') || pathname.startsWith(prefix));
}

function hasNodeParam(path: string): boolean {
  const query = path.split('#', 1)[0]?.split('?', 2)[1];
  if (!query) return false;
  return new URLSearchParams(query).has('node');
}

/** Node/binding query for a Connect procedure URL, or an empty string locally. */
export function remoteSubjectQuery(path: string): string {
  if (!isRemoteScoped(path)) return '';
  if (hasNodeParam(path)) {
    const query = path.split('#', 1)[0]?.split('?', 2)[1];
    const parsed = new URLSearchParams(query);
    const params = new URLSearchParams({ node: parsed.get('node') ?? '' });
    if (parsed.has('binding')) params.set('binding', parsed.get('binding') ?? '');
    return params.get('node') ? `?${params.toString()}` : '';
  }
  if (!activeSubject) return '';
  // A deep link arrives before discovery can verify the enrollment. Never
  // send a browser-selected read to an unbound node or fall back to local.
  if (!activeSubject.binding) throw new Error('Verify machine access before reading.');
  return '?' + new URLSearchParams({ node: activeSubject.node, binding: activeSubject.binding }).toString();
}

/** Append the selected machine to a REST path that supports remote relays. */
export function applyRemoteSubject(path: string): string {
  if (hasNodeParam(path)) return path;
  const query = remoteSubjectQuery(path);
  if (!query) return path;
  const hashIndex = path.indexOf('#');
  const base = hashIndex >= 0 ? path.slice(0, hashIndex) : path;
  const hash = hashIndex >= 0 ? path.slice(hashIndex) : '';
  const separator = base.includes('?') ? '&' : '?';
  return `${base}${separator}${query.slice(1)}${hash}`;
}
