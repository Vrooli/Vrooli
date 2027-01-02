import React, { useEffect, useState } from 'react';
import axios from 'axios';
import { Button } from '@vrooli/react-component-library/Button/2';

const stamp = value => new Date(value).toLocaleString();
const failureLabels = {
  network_error: 'The source could not be reached. The last saved snapshot is retained.',
  rate_limited: 'The source rate limited this check. The last saved snapshot is retained.',
  upstream_unavailable: 'The source returned an unavailable response. The last saved snapshot is retained.',
  upstream_rejected: 'The source rejected this check. Review the source URL and terms.',
  unexpected_content_type: 'The source returned an unexpected content type. The last saved snapshot is retained.',
  oversize_response: 'The source response exceeded the safety limit. The last saved snapshot is retained.',
  invalid_payload: 'The source response did not match the expected catalog format. The last saved snapshot is retained.',
};

const statusValues = new Set(['pending', 'refreshing', 'current', 'failed', 'stale', 'disabled']);
const comparisonValues = new Set(['unknown', 'matches', 'changed']);
const approvedHosts = new Set(['github.com', 'api.apis.guru', 'raw.githubusercontent.com', 'creativecommons.org']);

function safeSourceURL(value) {
  try {
    const url = new URL(value);
    return url.protocol === 'https:' && approvedHosts.has(url.hostname) && !url.username && !url.password && !url.port;
  } catch {
    return false;
  }
}

function validFingerprint(value) {
  return value && typeof value.sha256 === 'string' && /^[a-f0-9]{64}$/.test(value.sha256) &&
    Number.isSafeInteger(value.entries) && value.entries > 0;
}

function validTimestamp(value) {
  return value === undefined || typeof value === 'string' && Number.isFinite(Date.parse(value));
}

function validSource(item) {
  if (!(item && typeof item.name === 'string' && item.name.length > 0 &&
    statusValues.has(item.status) && typeof item.stale === 'boolean' &&
    safeSourceURL(item.source) && safeSourceURL(item.terms) && safeSourceURL(item.url) &&
    validFingerprint(item.bundled) &&
    (item.observed === undefined || validFingerprint(item.observed)) &&
    comparisonValues.has(item.comparison) &&
    (item.failure_code === undefined || typeof item.failure_code === 'string') &&
    ['attempted_at', 'fetched_at', 'previous_at', 'next_attempt'].every(key => validTimestamp(item[key])))) {
    return false;
  }
  if (item.observed === undefined) return item.comparison === 'unknown';
  return item.comparison === (item.observed.sha256 === item.bundled.sha256 ? 'matches' : 'changed') &&
    item.fetched_at !== undefined;
}

function validSourcePage(data) {
  if (!(data && Number.isSafeInteger(data.expected) && data.expected > 0 &&
    Array.isArray(data.sources) && data.sources.length === data.expected && data.sources.every(validSource))) {
    return false;
  }
  return new Set(data.sources.map(item => item.source)).size === data.expected;
}

function Source({ item }) {
  const changed = item.comparison === 'changed';
  return <article>
    <strong>{item.name}</strong>
    <p>Check {item.status} · {item.bundled.entries.toLocaleString()} bundled catalog listings</p>
    {item.observed && <p>
      <strong>{changed ? 'Source changed. Review before importing.' : 'Last observation matches the bundled source.'}</strong>
      {' '}{item.observed.entries.toLocaleString()} source rows detected on {stamp(item.fetched_at)}.
      {!changed && ' The source bytes match; row counts may differ after catalog normalization.'}
    </p>}
    {!item.observed && <p>No successful check yet.</p>}
    {item.failure_code && <p role="status">{failureLabels[item.failure_code] || 'The last source check failed. The last saved snapshot is retained.'}</p>}
    {item.attempted_at && <div>Last attempt {stamp(item.attempted_at)}</div>}
    {item.next_attempt && <div>Next attempt {stamp(item.next_attempt)}</div>}
    <p><a href={item.source} target="_blank" rel="noopener noreferrer">Source file</a>
      {' · '}<a href={item.terms} target="_blank" rel="noopener noreferrer">License terms</a></p>
    <details>
      <summary>Compare SHA-256 fingerprints</summary>
      <div>Bundled source <samp>{item.bundled.sha256}</samp></div>
      {item.observed && <div>Last observation <samp>{item.observed.sha256}</samp></div>}
    </details>
  </article>;
}

function SavedChecks({ endpoint }) {
  const [revision, refresh] = useState(0);
  const [sources, setSources] = useState(null);
  useEffect(() => {
    const controller = new AbortController();
    setSources(null);
    axios.get(endpoint, { signal: controller.signal, timeout: 10000 }).then(({ data }) => {
      if (!validSourcePage(data)) throw new Error();
      if (!controller.signal.aborted) setSources(data.sources);
    }).catch(() => {
      if (!controller.signal.aborted) setSources([]);
    });
    return () => controller.abort();
  }, [revision, endpoint]);

  if (!sources) return <p role="status">Reading saved checks…</p>;
  return <>
    <p>Daily checks compare source files. Listings stay unreviewed even when files match.
      Updates require a separate review and import.</p>
    {sources.length === 0 && <p role="alert">Saved directory checks unavailable.</p>}
    <div className="source-reports">
      {sources.map(item => <Source key={item.source} item={item} />)}
    </div>
    <Button onClick={() => refresh(n => n + 1)}>Reload saved checks</Button>
  </>;
}

export default function DirectorySources({ endpoint }) {
  const [open, setOpen] = useState(false);
  return <div className="directory-sources">
    <Button variant="outline" aria-expanded={open} onClick={() => setOpen(!open)}>Directory sources</Button>
    {open && <SavedChecks endpoint={endpoint} />}
  </div>;
}
