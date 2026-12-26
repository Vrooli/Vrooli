import React from 'react';
import axios from 'axios';
import { fireEvent, screen } from '@testing-library/react';
import { vi } from 'vitest';
import DirectorySources from './DirectorySources.jsx';
import { renderWithProviders as render } from './test-utils/renderWithProviders';

const fingerprint = { sha256: 'a'.repeat(64), entries: 42 };
const source = {
  name: 'Curated API list', status: 'current', stale: false,
  source: 'https://github.com/example/apis/blob/revision/providers.json',
  terms: 'https://creativecommons.org/licenses/by/4.0/',
  url: 'https://raw.githubusercontent.com/example/apis/main/providers.json',
  bundled: fingerprint, observed: fingerprint, comparison: 'matches',
  fetched_at: '2026-12-14T12:00:00Z', attempted_at: '2026-12-14T12:00:00Z',
};

beforeEach(() => vi.spyOn(axios, 'get').mockResolvedValue({ data: { expected: 1, sources: [source] } }));
afterEach(() => vi.restoreAllMocks());

async function openSources() {
  render(<DirectorySources endpoint="/api/integration-sources" />);
  fireEvent.click(screen.getByRole('button', { name: 'Directory sources' }));
  await screen.findByText('Curated API list');
}

test('shows verified source health and pinned attribution links', async () => {
  await openSources();
  expect(screen.getByText(/Last observation matches the bundled source/)).toBeVisible();
  expect(screen.getByRole('link', { name: 'Source file' })).toHaveAttribute('href', source.source);
  expect(screen.getByRole('link', { name: 'License terms' })).toHaveAttribute('href', source.terms);
});

test.each([
  ['lookalike host', { source: 'https://github.com.evil.test/example/apis' }],
  ['unsafe scheme', { terms: 'javascript:alert(1)' }],
  ['invalid hash', { bundled: { ...fingerprint, sha256: 'not-a-hash' } }],
  ['unknown state', { status: 'trusted' }],
  ['inconsistent comparison', { observed: { ...fingerprint, sha256: 'b'.repeat(64) } }],
])('rejects malformed source status: %s', async (_name, change) => {
  axios.get.mockResolvedValue({ data: { expected: 1, sources: [{ ...source, ...change }] } });
  render(<DirectorySources endpoint="/api/integration-sources" />);
  fireEvent.click(screen.getByRole('button', { name: 'Directory sources' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Saved directory checks unavailable.');
  expect(screen.queryByText('Curated API list')).toBeNull();
});

test('rejects a source page that duplicates a feed while claiming the full count', async () => {
  axios.get.mockResolvedValue({ data: { expected: 2, sources: [source, { ...source, name: 'Duplicate' }] } });
  render(<DirectorySources endpoint="/api/integration-sources" />);
  fireEvent.click(screen.getByRole('button', { name: 'Directory sources' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('Saved directory checks unavailable.');
});
