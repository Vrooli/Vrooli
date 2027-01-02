import React from 'react';
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { vi } from 'vitest';
import RepositorySearch from './RepositorySearch.jsx';
import { renderWithProviders as render } from './test-utils/renderWithProviders';

const result = {
  full_name: 'owner/awesome-free-ai-apis',
  description: 'A public API directory',
  url: 'https://github.com/owner/awesome-free-ai-apis',
  license: 'MIT License', spdx_id: 'MIT', topics: ['api', 'research'],
  stars: 42, forks: 3, archived: false, fork: false, updated_at: '2026-12-14T13:00:00Z',
};
const response = (overrides = {}) => ({
  ok: true, status: 200,
  json: async () => ({ results: [result], total_count: 21, next_page: 2, incomplete_results: false,
    searched_for: 'awesome free ai apis', source: 'GitHub repository search',
    source_url: 'https://docs.github.com/en/rest/search/search#search-repositories',
    terms_url: 'https://docs.github.com/en/site-policy/github-terms/github-terms-of-service',
    trust: 'unreviewed', rights_note: 'A repository license does not establish rights to use an API.', ...overrides }),
});

beforeEach(() => { global.fetch = vi.fn(); });
afterEach(() => { vi.restoreAllMocks(); });

test('searches GitHub only after explicit action and keeps provenance and rights attached', async () => {
  global.fetch.mockResolvedValue(response());
  render(<RepositorySearch term="awesome free ai apis" endpoint="/api/integrations/repositories" />);

  expect(global.fetch).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('button', { name: 'Search GitHub repositories' }));
  await screen.findByText('owner/awesome-free-ai-apis');
  expect(global.fetch).toHaveBeenCalledWith(
    '/api/integrations/repositories?search=awesome+free+ai+apis&page=1',
    expect.objectContaining({ credentials: 'omit', redirect: 'error', referrerPolicy: 'no-referrer' }),
  );
  expect(screen.getByText(/unreviewed repository leads/)).toBeInTheDocument();
  expect(screen.getByText(/A repository license does not establish rights/)).toBeInTheDocument();
  expect(screen.getByText(/MIT License \(MIT\)/)).toBeInTheDocument();

  fireEvent.click(screen.getByRole('button', { name: 'Next page' }));
  await waitFor(() => expect(global.fetch).toHaveBeenLastCalledWith(
    '/api/integrations/repositories?search=awesome+free+ai+apis&page=2', expect.any(Object),
  ));
});

test('does not send short or overlong queries', () => {
  const { rerender } = render(<RepositorySearch term="x" endpoint="/api/integrations/repositories" />);
  expect(screen.getByRole('button', { name: 'Search GitHub repositories' })).toBeDisabled();
  rerender(<RepositorySearch term={'x'.repeat(257)} endpoint="/api/integrations/repositories" />);
  expect(screen.getByRole('button', { name: 'Search GitHub repositories' })).toBeDisabled();
  expect(global.fetch).not.toHaveBeenCalled();
});

test('uses the UTF-8 byte minimum shared with the API', async () => {
  global.fetch.mockResolvedValue(response());
  render(<RepositorySearch term="é" endpoint="/api/integrations/repositories" />);
  const search = screen.getByRole('button', { name: 'Search GitHub repositories' });
  expect(search).toBeEnabled();
  fireEvent.click(search);
  await screen.findByText('owner/awesome-free-ai-apis');
  expect(global.fetch).toHaveBeenCalledWith(
    '/api/integrations/repositories?search=%C3%A9&page=1', expect.any(Object),
  );
});

test.each([
  ['repository host suffix', { results: [{ ...result, url: 'https://github.com.evil.test/owner/awesome-free-ai-apis' }] }],
  ['source link scheme', { source_url: 'javascript:alert(1)' }],
  ['topics shape', { results: [{ ...result, topics: 'untrusted text' }] }],
])('rejects malformed GitHub response metadata: %s', async (_name, overrides) => {
  global.fetch.mockResolvedValue(response(overrides));
  render(<RepositorySearch term="awesome free ai apis" endpoint="/api/integrations/repositories" />);
  fireEvent.click(screen.getByRole('button', { name: 'Search GitHub repositories' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('GitHub search is unavailable');
  expect(screen.queryByRole('link', { name: 'owner/awesome-free-ai-apis' })).toBeNull();
});

test('accepts a final page without an optional next-page field', async () => {
  global.fetch.mockResolvedValue(response({ next_page: undefined }));
  render(<RepositorySearch term="awesome free ai apis" endpoint="/api/integrations/repositories" />);
  fireEvent.click(screen.getByRole('button', { name: 'Search GitHub repositories' }));
  await screen.findByText('owner/awesome-free-ai-apis');
  expect(screen.queryByRole('button', { name: 'Next page' })).toBeNull();
});

test('reports upstream rate limiting without automatically retrying', async () => {
  global.fetch.mockResolvedValue({ ok: false, status: 429 });
  render(<RepositorySearch term="firecrawl" endpoint="/api/integrations/repositories" />);
  fireEvent.click(screen.getByRole('button', { name: 'Search GitHub repositories' }));
  expect(await screen.findByRole('alert')).toHaveTextContent('rate-limited');
  expect(global.fetch).toHaveBeenCalledTimes(1);
});
