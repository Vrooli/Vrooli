import React, { useEffect, useState } from 'react';
import axios from 'axios';
import { Button } from '@vrooli/react-component-library/Button/2';

const stamp = value => new Date(value).toLocaleString();

function Source({ item }) {
  const changed = item.comparison === 'changed';
  return <article>
    <strong>{item.name}</strong>
    <p>Check {item.status} · {item.bundled.entries.toLocaleString()} bundled</p>
    {item.observed && <p>
      <strong>{changed ? 'Source changed. Review before importing.' : 'Last observation matches the bundled source.'}</strong>
      {' '}{item.observed.entries.toLocaleString()} entries on {stamp(item.fetched_at)}
    </p>}
    {!item.observed && <p>No successful check yet.</p>}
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
      if (!data?.expected || !Array.isArray(data.sources) || data.sources.length !== data.expected) throw new Error();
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
