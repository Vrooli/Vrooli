import React from 'react';
import { fireEvent, screen } from '@testing-library/react';
import { vi } from 'vitest';
import axios from 'axios';
import Integrations, { IntegrationResults } from './Integrations.jsx';
import { renderWithProviders as render } from './test-utils/renderWithProviders';

test('orders source groups by the best catalog relevance score without changing trust labels', () => {
  render(<IntegrationResults catalog={{ results: [
    { id: 'openalex', catalog_id: 'scholarly.openalex', kind: 'scholarly', name: 'OpenAlex', description: 'Scholarly search', score: 0.8, trust: 'built_in' },
    { id: 'openalex', catalog_id: 'hub.openalex', kind: 'hub', name: 'OpenAlex', description: 'API key connector', score: 0.6, trust: 'built_in' },
    { id: 'api', catalog_id: 'openapi.google', kind: 'openapi', name: 'Google Search Console API', description: 'Unreviewed listing', score: 1, trust: 'unreviewed' },
  ] }} term="Google Search Console" />);

  const summaries = [...screen.getByTestId('integration-directory').querySelectorAll('details > summary')].map(node => node.textContent);
  expect(summaries[0]).toContain('APIs.guru');
  expect(summaries[1]).toContain('Web Search · scholarly indexes');
  expect(summaries[2]).toContain('Integration Hub · API key management');
  expect(screen.getByText('Google Search Console API')).toBeVisible();
});

test('shows each result source beside the integration', () => {
  render(<IntegrationResults catalog={{ results: [
    { id: 'europepmc', catalog_id: 'scholarly.europepmc', kind: 'scholarly', name: 'Europe PMC', description: 'Biomedical publications', score: 1, source_name: 'Europe PMC', source_url: 'https://dev.europepmc.org/RestfulWebService', rights_note: 'Verify item-specific rights.' },
  ], total: 1 }} />);
  expect(screen.getByRole('link', { name: 'Europe PMC' })).toHaveAttribute('href', 'https://dev.europepmc.org/RestfulWebService');
  expect(screen.getByText('Verify item-specific rights.', { exact: false })).toBeInTheDocument();
  expect(screen.queryByText(/RitOnchain/)).not.toBeInTheDocument();
});

test('shows official MCP endpoints as client endpoints with source attribution', () => {
  render(<IntegrationResults catalog={{ results: [
    { id: 'cloudflare-api', catalog_id: 'mcp.cloudflare-api', kind: 'mcp', name: 'Cloudflare API', description: 'API tools can change account resources', url: 'https://mcp.cloudflare.com/mcp', source_name: 'Cloudflare MCP Server', source_url: 'https://github.com/cloudflare/mcp', score: 1, trust: 'built_in' },
    { id: 'linear-readonly', catalog_id: 'mcp.linear-readonly', kind: 'mcp', name: 'Linear (read-only)', description: 'Read-only issue research', url: 'https://mcp.linear.app/mcp/readonly', source_name: 'Linear MCP documentation', source_url: 'https://linear.app/docs/mcp', score: 1, trust: 'built_in' },
    { id: 'supabase-research', catalog_id: 'mcp.supabase-research', kind: 'mcp', name: 'Supabase (read-only database mode)', description: 'Review tool groups and scope to a project', url: 'https://mcp.supabase.com/mcp?read_only=true&features=docs,database,debugging,development', source_name: 'Supabase MCP Server documentation', source_url: 'https://supabase.com/docs/guides/ai-tools/mcp', score: 1, trust: 'built_in' },
    { id: 'sentry-observability', catalog_id: 'mcp.sentry-observability', kind: 'mcp', name: 'Sentry', description: 'Project management tools may change resources', url: 'https://mcp.sentry.dev/mcp', source_name: 'Sentry MCP documentation', source_url: 'https://docs.sentry.io/product/sentry-mcp/', score: 1, trust: 'built_in' },
    { id: 'notion-workspace', catalog_id: 'mcp.notion-workspace', kind: 'mcp', name: 'Notion', description: 'Tools can create or edit workspace content', url: 'https://mcp.notion.com/mcp', source_name: 'Notion MCP documentation', source_url: 'https://developers.notion.com/guides/mcp/overview', score: 1, trust: 'built_in' },
    { id: 'stripe-payments', catalog_id: 'mcp.stripe-payments', kind: 'mcp', name: 'Stripe (payments; write-capable)', description: 'Review every proposed operation', url: 'https://mcp.stripe.com', source_name: 'Stripe MCP documentation', source_url: 'https://docs.stripe.com/mcp', score: 1, trust: 'built_in' },
  ], total: 6 }} />);

  expect(screen.getByRole('link', { name: 'MCP endpoint for Cloudflare API ↗' })).toHaveAttribute('href', 'https://mcp.cloudflare.com/mcp');
  expect(screen.getByRole('link', { name: 'Cloudflare MCP Server' })).toHaveAttribute('href', 'https://github.com/cloudflare/mcp');
  expect(screen.getByRole('link', { name: 'MCP endpoint for Linear (read-only) ↗' })).toHaveAttribute('href', 'https://mcp.linear.app/mcp/readonly');
  expect(screen.getByRole('link', { name: 'Linear MCP documentation' })).toHaveAttribute('href', 'https://linear.app/docs/mcp');
  expect(screen.getByRole('link', { name: 'MCP endpoint for Supabase (read-only database mode) ↗' })).toHaveAttribute('href', 'https://mcp.supabase.com/mcp?read_only=true&features=docs,database,debugging,development');
  expect(screen.getByRole('link', { name: 'Sentry MCP documentation' })).toHaveAttribute('href', 'https://docs.sentry.io/product/sentry-mcp/');
  expect(screen.getByRole('link', { name: 'MCP endpoint for Notion ↗' })).toHaveAttribute('href', 'https://mcp.notion.com/mcp');
  expect(screen.getByRole('link', { name: 'Notion MCP documentation' })).toHaveAttribute('href', 'https://developers.notion.com/guides/mcp/overview');
  expect(screen.getByRole('link', { name: 'MCP endpoint for Stripe (payments; write-capable) ↗' })).toHaveAttribute('href', 'https://mcp.stripe.com');
  expect(screen.getByRole('link', { name: 'Stripe MCP documentation' })).toHaveAttribute('href', 'https://docs.stripe.com/mcp');
  fireEvent.click(screen.getByText('Built-in MCP servers (6)'));
  expect(screen.getByText(/Public tools work without a key/)).toBeVisible();
  expect(screen.getByText(/OAuth and server availability are not verified by this directory/)).toBeVisible();
});

test('explains that managed credentials without a provider check remain unverified', () => {
  render(<IntegrationResults catalog={{ results: [
    { id: 'jina', catalog_id: 'hub.jina', kind: 'hub', name: 'Jina AI', description: 'Web search and page reading', score: 1, trust: 'built_in' },
  ] }} term="Jina" />);

  expect(screen.getByText(/No provider health check is declared; a saved key remains unverified/)).toBeVisible();
  expect(screen.queryByText(/integration-hub verify --connector jina/)).not.toBeInTheDocument();
});

test('shows the separate explicit binding and command for Firecrawl page scraping', () => {
  render(<IntegrationResults catalog={{ results: [
    { id: 'firecrawl', catalog_id: 'hub.firecrawl', kind: 'hub', name: 'Firecrawl', description: 'Web search and scraping', scope: 'search', bound_search: true, score: 1, trust: 'built_in' },
  ] }} term="Firecrawl" />);

  fireEvent.click(screen.getByText('Scrape one page with your Firecrawl API key'));
  expect(screen.getByText(/Bind this saved key for page fetches/)).toBeVisible();
  expect(screen.getByText('integration-hub bind --id ID --connector firecrawl --scenario web-search --context page-fetch --required-scope search')).toBeVisible();
  expect(screen.getByText('integration-hub scrape --id ID --url https://example.org/page')).toBeVisible();
  expect(screen.getByRole('link', { name: 'Firecrawl scrape API contract ↗' })).toHaveAttribute('href', 'https://docs.firecrawl.dev/api-reference/endpoint/scrape');
});

test('shows per-entry community attribution and distinguishes directory licenses from API terms', () => {
  render(<IntegrationResults catalog={{
    openapi_source: 'https://api.apis.guru/v2/list.json',
    openapi_license: 'https://github.com/APIs-guru/openapi-directory#licenses',
    public_apis_source: 'https://github.com/public-apis/public-apis/blob/revision/README.md',
    public_apis_license: 'https://github.com/public-apis/public-apis/blob/revision/LICENSE',
    results: [
      { id: 'community-api', kind: 'community', name: 'Community API', description: 'Reported listing', score: 1, trust: 'unreviewed', url: 'https://example.com', source_name: 'Awesome Free AI APIs by @RitOnchain', source_url: 'https://github.com/RitOnchain/awesome-free-ai-apis', license_url: 'https://creativecommons.org/licenses/by/4.0/', rights_note: 'Metadata adaptation only.' },
      { id: 'example.com:test', kind: 'openapi', name: 'Example API', description: 'Specification listing', score: 1, trust: 'unreviewed', url: 'https://api.apis.guru/v2/specs/example.com/test/1/openapi.json' },
      { id: 'public-api', kind: 'public-apis', name: 'Public API', description: 'Repository listing', score: 1, trust: 'unreviewed', url: 'https://example.org' },
    ],
  }} term="API" />);

  expect(screen.getByRole('link', { name: 'Awesome Free AI APIs by @RitOnchain' })).toHaveAttribute('href', 'https://github.com/RitOnchain/awesome-free-ai-apis');
  expect(screen.getByRole('link', { name: 'CC BY 4.0' })).toHaveAttribute('href', 'https://creativecommons.org/licenses/by/4.0/');
  expect(screen.getByText(/This directory’s license does not establish rights to an individual specification/)).toBeVisible();
  expect(screen.getByText(/does not grant rights to use an API/)).toBeVisible();
});

test('shows pinned, unreviewed Awesome MCP repository attribution and license', () => {
  render(<IntegrationResults catalog={{
    awesome_mcp_source: 'https://github.com/punkpeye/awesome-mcp-servers/blob/revision/README.md',
    awesome_mcp_license: 'https://github.com/punkpeye/awesome-mcp-servers/blob/revision/LICENSE',
    results: [{
      id: 'firecrawl-server', kind: 'awesome-mcp', name: 'firecrawl/firecrawl-mcp-server',
      description: 'Web scraping tools', category: 'Browser Automation', url: 'https://github.com/firecrawl/firecrawl-mcp-server',
      score: 1, trust: 'unreviewed', source_name: 'Awesome MCP Servers by punkpeye',
      source_url: 'https://github.com/punkpeye/awesome-mcp-servers/blob/revision/README.md#L622',
      license_url: 'https://github.com/punkpeye/awesome-mcp-servers/blob/revision/LICENSE',
      rights_note: 'Each linked project has its own license.',
    }], total: 1,
  }} term="firecrawl" />);

  expect(screen.getByText('Awesome MCP Servers · unreviewed repositories (1)')).toBeVisible();
  expect(screen.getByRole('link', { name: 'Awesome MCP Servers by punkpeye' })).toHaveAttribute('href', 'https://github.com/punkpeye/awesome-mcp-servers/blob/revision/README.md#L622');
  expect(screen.getByRole('link', { name: 'License' })).toHaveAttribute('href', 'https://github.com/punkpeye/awesome-mcp-servers/blob/revision/LICENSE');
  expect(screen.getByText(/do not install or execute a server/)).toBeVisible();
  expect(screen.getByText('Category: Browser Automation · Unreviewed source repository')).toBeVisible();
});

test('offers further ranked catalog pages when the bounded preview has more results', () => {
  const loadMore = vi.fn();
  render(<IntegrationResults catalog={{ total: 101, results: [
    { id: 'firecrawl', kind: 'hub', name: 'Firecrawl', description: 'Managed API key connector', score: 1, trust: 'built_in' },
  ] }} onLoadMore={loadMore} />);

  const button = screen.getByRole('button', { name: 'Load more integrations (100 remaining)' });
  fireEvent.click(button);
  expect(loadMore).toHaveBeenCalledOnce();
});

test('fetches and appends the next directory page on demand', async () => {
  const get = vi.spyOn(axios, 'get').mockImplementation((_endpoint, { params }) => Promise.resolve({ data: {
    total: 2,
    results: params.offset === 0
      ? [{ id: 'firecrawl', kind: 'hub', name: 'Firecrawl', description: 'Built-in connector', score: 1, trust: 'built_in' }]
      : [{ id: 'sample-api', kind: 'public-apis', name: 'Sample API', description: 'External listing', score: 0.5, trust: 'unreviewed' }],
  } }));
  try {
    render(<Integrations endpoint="/api/integrations" term="research" />);
    expect(await screen.findByText('Firecrawl')).toBeVisible();
    fireEvent.click(screen.getByRole('button', { name: 'Load more integrations (1 remaining)' }));
    expect(await screen.findByText('Sample API')).toBeVisible();
    expect(get).toHaveBeenNthCalledWith(2, '/api/integrations', { params: { q: 'research', limit: 100, offset: 1 } });
  } finally {
    get.mockRestore();
  }
});

test('links to key setup only for reviewed Hub connectors with HTTPS pages', () => {
  const row = { id: 'firecrawl', name: 'Firecrawl', kind: 'hub', trust: 'built_in', key_page: 'https://www.firecrawl.dev/app/api-keys' };
  render(<IntegrationResults catalog={{ results: [
    row,
    { ...row, id: 'unsafe', trust: 'unreviewed' },
    { ...row, id: 'invalid', key_page: 'javascript:alert(1)' },
    { ...row, kind: 'community', trust: 'unreviewed' },
  ] }} />);
  expect(screen.getByText(/Get an API key for Firecrawl/)).toHaveAttribute('href', row.key_page);
  expect(screen.getByText(/integration-hub connect /)).toHaveTextContent('integration-hub connect firecrawl');
});

test('opens related provider options and limits setup to reviewed MCP entries', () => {
  let selected;
  render(<IntegrationResults onProvider={id => { selected = id; }} catalog={{ results: [
    { id: 'firecrawl-oauth', kind: 'mcp', name: 'Firecrawl', trust: 'built_in', provider_id: 'firecrawl', access_mode: 'oauth' },
    { id: 'foreign', kind: 'awesome-mcp', name: 'Foreign', trust: 'unreviewed', provider_id: 'foreign', access_mode: 'public' },
  ], total: 2 }} term="scrape" />);
  fireEvent.click(screen.getByText('All options for firecrawl'));
  expect(selected).toBe('firecrawl');
  expect(screen.getByText('integration-hub connect firecrawl --mcp firecrawl-oauth')).toBeInTheDocument();
  expect(screen.queryByText(/All options for foreign|integration-hub connect foreign/)).toBeNull();
});
