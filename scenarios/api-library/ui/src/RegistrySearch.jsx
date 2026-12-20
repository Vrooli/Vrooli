import { Button } from '@vrooli/react-component-library/Button/2';
import React, { useEffect, useRef, useState } from 'react';

const pageLimit = 20;

function readRegistryPage(data) {
  if (!Array.isArray(data?.results) || data.results.length > pageLimit || data.trust !== 'unreviewed' ||
      typeof data.source_url !== 'string' || typeof data.terms_url !== 'string' || typeof data.license_url !== 'string') {
    throw new Error('Invalid registry search response');
  }
  for (const result of data.results) {
    if (typeof result.name !== 'string' || typeof result.version !== 'string' ||
        typeof result.record_url !== 'string' || result.trust !== 'unreviewed') {
      throw new Error('Invalid registry result');
    }
  }
  return data;
}

// Send only the explicit search term; browsing the local directory never
// forwards a query to the public Registry.
export default function RegistrySearch({ term, endpoint }) {
  const [page, setPage] = useState(null);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const pending = useRef(null);
  useEffect(() => () => pending.current?.abort(), []);

  const searchLength = Array.from(term.trim()).length;
  const tooShort = searchLength > 0 && searchLength < 3;
  const tooLong = new TextEncoder().encode(term).length > 256;

  async function search(cursor) {
    const controller = new AbortController();
    pending.current = controller;
    const timer = setTimeout(() => controller.abort(), 10000);
    setBusy(true);
    setFailed(false);
    try {
      const params = new URLSearchParams({ search: term });
      if (cursor) params.set('cursor', cursor);
      const response = await fetch(endpoint + '?' + params, {
        credentials: 'omit', redirect: 'error', referrerPolicy: 'no-referrer', signal: controller.signal,
      });
      if (!response.ok) throw new Error('Registry search failed');
      setPage(readRegistryPage(await response.json()));
    } catch {
      setFailed(true);
    } finally {
      clearTimeout(timer);
      setBusy(false);
    }
  }

  return (
    <section className="integration-directory" aria-label="Public MCP Registry">
      <Button variant="secondary" type="button" disabled={busy || tooShort || tooLong} onClick={() => search()}>
        {busy ? 'Searching…' : 'Search public MCP Registry'}
      </Button>
      {tooShort ? <p>Use at least 3 characters to search the public MCP Registry.</p> :
        tooLong ? <p>Shorten the public search term to 256 bytes or fewer.</p> :
          <p>This sends “{term}” to registry.modelcontextprotocol.io through the API Library. Check the publisher and permissions before installing any server.</p>}
      {failed && <p role="alert">Registry search failed. Local results remain available.</p>}
      {page && <>
        <h3>{page.source} · unreviewed</h3>
        {!page.results.length && <p>No active servers on this page.</p>}
        <p>Source: the <a href={page.source_url} rel="noreferrer">Official MCP Registry</a>. Registry metadata is dedicated to <a href={page.license_url} rel="noreferrer">CC0 1.0</a> under its <a href={page.terms_url} rel="noreferrer">terms</a>. Active and latest are Registry metadata; listings and publisher details have not been reviewed by Vrooli and do not imply endorsement, safety, availability, or permission to use a server.</p>
        <ul>{page.results.map(({ name, title, description, website, published_at: publishedAt, updated_at: updatedAt, version, hosted, packaged, record_url: recordUrl }) => (
          <li key={name}>
            <strong>{name}</strong>
            <span>Version {version}{hosted && ' · Hosted'}{packaged && ' · Package'}</span>
            {title && <span>{title}</span>}
            {description && <p>{description}</p>}
            {website && <a rel="noreferrer" href={website}>Project site ↗</a>}
            {(publishedAt || updatedAt) && <span>Registry dates · Published {publishedAt || 'unknown'} · Updated {updatedAt || 'unknown'}</span>}
            <a rel="noreferrer" href={recordUrl}>Registry record ↗</a>
          </li>
        ))}</ul>
        {page.next_cursor && <Button variant="secondary" disabled={busy} onClick={() => search(page.next_cursor)}>Next page</Button>}
      </>}
    </section>
  );
}
