import { Button } from '@vrooli/react-component-library/Button/2';
import React, { useEffect, useRef, useState } from 'react';

const pageLimit = 20;

function isHTTPSHost(value, host) {
  try {
    const url = new URL(value);
    return url.protocol === 'https:' && url.hostname === host && !url.username && !url.password && !url.port;
  } catch {
    return false;
  }
}

function readRepositoryPage(data) {
  if (!Array.isArray(data?.results) || data.results.length > pageLimit || data.trust !== 'unreviewed' ||
      !isHTTPSHost(data.source_url, 'docs.github.com') || !isHTTPSHost(data.terms_url, 'docs.github.com') ||
      typeof data.rights_note !== 'string' || !Number.isSafeInteger(data.total_count) || data.total_count < 0 ||
      data.next_page !== undefined && (!Number.isSafeInteger(data.next_page) || data.next_page < 0 || data.next_page > 10) ||
      typeof data.incomplete_results !== 'boolean' || typeof data.source !== 'string') {
    throw new Error('Invalid repository search response');
  }
  for (const result of data.results) {
    if (typeof result.full_name !== 'string' || typeof result.url !== 'string' ||
        !/^[-\w.]+\/[-\w.-]+$/.test(result.full_name) ||
        result.url !== `https://github.com/${result.full_name}` || !isHTTPSHost(result.url, 'github.com') ||
        !Number.isSafeInteger(result.stars) || result.stars < 0 || !Number.isSafeInteger(result.forks) || result.forks < 0 ||
        typeof result.archived !== 'boolean' || typeof result.fork !== 'boolean' ||
        result.license !== undefined && typeof result.license !== 'string' ||
        result.spdx_id !== undefined && typeof result.spdx_id !== 'string' ||
        result.description !== undefined && typeof result.description !== 'string' ||
        result.topics !== undefined && (!Array.isArray(result.topics) || result.topics.some((topic) => typeof topic !== 'string')) ||
        result.updated_at !== undefined && typeof result.updated_at !== 'string') {
      throw new Error('Invalid repository search result');
    }
  }
  return data;
}

// Search terms leave the local directory only when the operator presses Search.
export default function RepositorySearch({ term, endpoint }) {
  const [page, setPage] = useState(null);
  const [busy, setBusy] = useState(false);
  const [failure, setFailure] = useState('');
  const pending = useRef(null);
  useEffect(() => () => {
    const active = pending.current;
    pending.current = null;
    active?.abort();
  }, []);

  const searchLength = new TextEncoder().encode(term.trim()).length;
  const tooShort = searchLength > 0 && searchLength < 2;
  const tooLong = searchLength > 256;

  async function search(pageNumber = 1) {
    const controller = new AbortController();
    pending.current?.abort();
    pending.current = controller;
    let timedOut = false;
    const timer = setTimeout(() => { timedOut = true; controller.abort(); }, 10000);
    setBusy(true);
    setFailure('');
    try {
      const params = new URLSearchParams({ search: term.trim(), page: String(pageNumber) });
      const response = await fetch(`${endpoint}?${params}`, {
        credentials: 'omit', redirect: 'error', referrerPolicy: 'no-referrer', signal: controller.signal,
      });
      if (response.status === 429) throw new Error('rate-limited');
      if (!response.ok) throw new Error('unavailable');
      setPage(readRepositoryPage(await response.json()));
    } catch (error) {
      if (pending.current === controller) {
        setFailure(timedOut ? 'timed-out' : error instanceof Error && error.message === 'rate-limited' ? 'rate-limited' : 'unavailable');
      }
    } finally {
      clearTimeout(timer);
      if (pending.current === controller) {
        pending.current = null;
        setBusy(false);
      }
    }
  }

  return (
    <section className="integration-directory" aria-label="GitHub repository search">
      <Button variant="secondary" type="button" disabled={busy || tooShort || tooLong} onClick={() => search()}>
        {busy ? 'Searching GitHub…' : 'Search GitHub repositories'}
      </Button>
      {tooShort ? <p>Use at least 2 characters to search public repositories.</p> :
        tooLong ? <p>Shorten the repository search term to 256 bytes or fewer.</p> :
          <p>This sends “{term}” to GitHub only when you press Search. Results are unreviewed repository leads; they do not add a source, connector, or executable tool.</p>}
      {failure && <p role="alert">{failure === 'rate-limited' ? 'GitHub search is rate-limited. Wait a minute before trying again.' : failure === 'timed-out' ? 'GitHub search timed out. Local results remain available.' : 'GitHub search is unavailable. Local results remain available.'}</p>}
      {page && <>
        <h3>{page.source} · unreviewed</h3>
        <p>Source: <a href={page.source_url} rel="noreferrer">GitHub REST API documentation</a>. See <a href={page.terms_url} rel="noreferrer">GitHub terms</a>. {page.rights_note}</p>
        {!page.results.length && <p>No repositories found for this page.</p>}
        <ul>{page.results.map((repo) => (
          <li key={repo.full_name}>
            <strong><a href={repo.url} rel="noreferrer">{repo.full_name}</a></strong>
            <span>{repo.stars.toLocaleString()} stars · {repo.forks.toLocaleString()} forks{repo.archived ? ' · Archived' : ''}{repo.fork ? ' · Fork' : ''}</span>
            {repo.description && <p>{repo.description}</p>}
            <span>GitHub-reported license: {repo.license || 'not reported'}{repo.spdx_id ? ` (${repo.spdx_id})` : ''}. Verify it at the repository and review provider terms.</span>
            {repo.topics?.length > 0 && <span>Topics: {repo.topics.join(', ')}</span>}
            {repo.updated_at && <span>Updated {new Date(repo.updated_at).toLocaleDateString()}</span>}
          </li>
        ))}</ul>
        {page.incomplete_results && <p role="status">GitHub reports these results may be incomplete.</p>}
        {page.next_page > 0 && <Button variant="secondary" type="button" disabled={busy} onClick={() => search(page.next_page)}>Next page</Button>}
      </>}
    </section>
  );
}
