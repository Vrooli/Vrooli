import { Button } from '@vrooli/react-component-library/Button/2';
import React, { useEffect, useRef, useState } from 'react';

const registry = 'https://registry.modelcontextprotocol.io/v0.1/servers';

const pageLimit = 20;
const byteLimit = 2 * 1024 * 1024;

async function readRegistryPage(response, cursor) {
  if (!response.ok || !response.body) throw new Error();
  const reader = response.body.getReader();
  const decoder = new TextDecoder('utf-8', { fatal: true });
  let size = 0;
  let text = '';
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      size += value.byteLength;
      if (size > byteLimit) throw new Error();
      text += decoder.decode(value, { stream: true });
    }
  } finally {
    await reader.cancel();
  }
  const data = JSON.parse(text + decoder.decode());
  if (!Array.isArray(data.servers) || data.servers.length > pageLimit) throw new Error();
  const results = new Map();
  for (const row of data.servers) {
    const meta = row?._meta?.['io.modelcontextprotocol.registry/official'];
    if (meta?.status !== 'active' || meta.isLatest === false) continue;
    const { name, version, packages, remotes } = row.server ?? {};
    if (typeof name !== 'string' || name.length > 255 || results.has(name) ||
        !/^[a-zA-Z0-9][a-zA-Z0-9.-]*\/[a-zA-Z0-9_][a-zA-Z0-9._-]*$/.test(name) ||
        typeof version !== 'string' || !/^[a-zA-Z0-9][a-zA-Z0-9.+_-]{0,127}$/.test(version)) continue;
    const hosted = Array.isArray(remotes) && remotes.length > 0;
    const packaged = Array.isArray(packages) && packages.length > 0;
    results.set(name, { name, version, hosted, packaged });
  }
  const next = data.metadata?.nextCursor;
  const valid = typeof next === 'string' && /^[A-Za-z0-9_./:+%=-]{1,512}$/.test(next) && next !== cursor;
  return { results: [...results.values()], cursor: valid ? next : null };
}

// Send only the explicit search term. A registry namespace identifies the
// publisher, but does not establish endorsement by a named service.
export default function RegistrySearch({ term }) {
  const [page, setPage] = useState(null);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const pending = useRef(null);
  useEffect(() => () => pending.current?.abort(), []);

  const tooLong = new TextEncoder().encode(term).length > 256;

  async function search(cursor) {
    const controller = new AbortController();
    pending.current = controller;
    const timer = setTimeout(() => controller.abort(), 10000);
    setBusy(true);
    setFailed(false);
    try {
      const params = new URLSearchParams({ search: term, version: 'latest', limit: String(pageLimit) });
      if (cursor) params.set('cursor', cursor);
      const response = await fetch(registry + '?' + params, {
        credentials: 'omit', redirect: 'error', referrerPolicy: 'no-referrer', signal: controller.signal,
      });
      setPage(await readRegistryPage(response, cursor));
    } catch {
      setFailed(true);
    } finally {
      clearTimeout(timer);
      setBusy(false);
    }
  }

  return (
    <section className="integration-directory" aria-label="Public MCP Registry">
      <Button variant="secondary" type="button" disabled={busy || tooLong} onClick={() => search()}>
        {busy ? 'Searching…' : 'Search public MCP Registry'}
      </Button>
      {tooLong ? <p>Shorten the public search term to 256 bytes or fewer.</p> : <p>This sends “{term}” to registry.modelcontextprotocol.io. Check the publisher and permissions before installing any server.</p>}
      {failed && <p role="alert">Registry search failed. Local results remain available.</p>}
      {page && <>
        <h3>Public MCP Registry · unreviewed</h3>
        {!page.results.length && <p>No active servers on this page.</p>}
        <ul>{page.results.map(({ name, version, hosted, packaged }) => (
          <li key={name}>
            <strong>{name}</strong>
            <span>Version {version}{hosted && ' · Hosted'}{packaged && ' · Package'}</span>
            <a rel="noreferrer" href={registry + '/' + encodeURIComponent(name) + '/versions/' + encodeURIComponent(version)}>Registry record ↗</a>
          </li>
        ))}</ul>
        {page.cursor && <Button variant="secondary" disabled={busy} onClick={() => search(page.cursor)}>Next page</Button>}
      </>}
    </section>
  );
}
