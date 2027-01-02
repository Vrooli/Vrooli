import React, { useEffect, useState } from 'react';
import axios from 'axios';
import { Button } from '@vrooli/react-component-library/Button/2';
import './ModelRates.css';

function Price({ current, previous, label }) {
  const changed = previous !== undefined && (current ?? 'Unknown') !== previous;
  return <div className="token-price">
    <span>{label}</span>
    <strong>{current ?? 'Unknown'}</strong>
    {changed && <small>Previously {previous}</small>}
  </div>;
}

const stamp = value => new Date(value).toLocaleString();

export default function ModelRates({ endpoint }) {
  const [data, setData] = useState(null);
  const [failed, setFailed] = useState(false);
  const [loading, setLoading] = useState(false);
  const [revision, setRevision] = useState(0);
  const [query, setQuery] = useState('');
  const [changes, setChanges] = useState(false);
  const [limit, setLimit] = useState(30);

  useEffect(() => {
    const controller = new AbortController();
    setLoading(true);
    axios.get(endpoint, { signal: controller.signal, timeout: 10000 }).then(({ data: saved }) => {
      if (controller.signal.aborted) return;
      if (!Array.isArray(saved?.models)) throw new Error('Missing model rates');
      setData(saved);
      setFailed(false);
    }).catch(() => {
      if (!controller.signal.aborted) setFailed(true);
    }).finally(() => {
      if (!controller.signal.aborted) setLoading(false);
    });
    return () => controller.abort();
  }, [endpoint, revision]);

  const term = query.trim().toLowerCase();
  const matches = data?.models.filter(row => (!changes || row.change) && row.id.toLowerCase().includes(term)) || [];
  const delta = data?.models.filter(row => row.change).length ?? 0;
  return <section className="model-rates" aria-label="OpenRouter model rates">
    <div className="rates-toolbar">
      <h2>OpenRouter model rates</h2>
      <Button variant="secondary" disabled={loading} onClick={() => setRevision(n => n + 1)}>
        {loading ? 'Loading…' : 'Reload saved rates'}
      </Button>
    </div>
    <p>Default USD per million input or output tokens from the <a href="https://openrouter.ai/docs/guides/overview/models" rel="noreferrer">OpenRouter model catalog</a>.
      {' '}Long prompts, time windows, tools and other charges can change the total.</p>
    {failed && <p role="alert">Could not load saved rates. Any prices shown may be out of date.</p>}
    {data && <>
      {data.status === 'disabled' && <p role="status">Automatic refresh is off.</p>}
      {data.status === 'failed' && <p role="alert">The last provider refresh failed.</p>}
      {data.status === 'refreshing' && <p role="status">Refreshing the price catalog…</p>}
      <p className="rates-dates">
        {data.fetched_at ? <>
          {data.stale && <strong>Stale prices · </strong>}
          Retrieved {stamp(data.fetched_at)}
        </> : 'No successful refresh yet.'}
        {data.next_attempt && data.status !== 'refreshing' && <> · Next attempt {stamp(data.next_attempt)}</>}
      </p>
      {data.fetched_at && <>
        <div className="rates-toolbar">
          <input type="search" aria-label="Filter model rates" placeholder="Filter by provider or model ID"
            value={query} onChange={e => { setQuery(e.target.value); setLimit(30); }} />
          {data.previous_at && <label>
            <input type="checkbox" checked={changes} onChange={e => { setChanges(e.target.checked); setLimit(30); }} />
            {' '}Changes since {stamp(data.previous_at)} ({delta})
          </label>}
        </div>
        <p role="status">{matches.length ? `Showing ${Math.min(limit, matches.length)} of ${matches.length} models` : 'No matching rates.'}</p>
        <ul>
          {matches.slice(0, limit).map(row => (
            <li key={row.id}>
              <div>
                <strong>{row.id}</strong>
                {row.change && <span className="rate-change">{row.change}</span>}
                {row.current?.conditional && <div>Conditional rates apply</div>}
                {row.previous?.conditional && !row.current?.conditional && <div>Previously conditional</div>}
              </div>
              {row.current ? ['input', 'output'].map(field => (
                <Price key={field} current={row.current[field]} previous={row.previous?.[field] ?? (row.previous ? 'Unknown' : undefined)}
                  label={field === 'input' ? 'Input' : 'Output'} />
              )) : <span>Removed from the latest feed</span>}
            </li>
          ))}
        </ul>
        {matches.length > limit && <Button variant="secondary" onClick={() => setLimit(n => n + 30)}>Show more models</Button>}
      </>}
    </>}
  </section>;
}
