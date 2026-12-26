import React from 'react';
import { act, fireEvent, screen } from '@testing-library/react';
import { vi } from 'vitest';
import { renderWithProviders as render } from './test-utils/renderWithProviders';
import axios from 'axios';
import App from './App.jsx';

vi.mock('axios', () => {
  const get = vi.fn().mockReturnValue({ data: [] });
  const post = vi.fn().mockReturnValue({ data: { results: [] } });
  const axios = { get, post };
  axios.default = axios;
  return { __esModule: true, default: axios, get, post };
});

vi.mock('@vrooli/api-base', () => ({
  resolveApiBase: () => '/api',
  buildApiUrl: (path, { baseUrl } = {}) => `${baseUrl || '/api'}${path}`,
}));

vi.mock('@vrooli/react-component-library/AppShell/2', async () => {
  const React = await import('react');
  return {
    AppShell: ({ brand, items, onNavigate, children }) => React.createElement(
      'div',
      { 'data-testid': 'app-shell' },
      React.createElement('div', { 'data-testid': 'app-shell-brand' }, brand),
      React.createElement(
        'nav',
        { 'aria-label': 'Application navigation' },
        items.map((item) => React.createElement(
          'a',
          {
            key: item.id,
            href: item.href,
            'aria-current': item.current ? 'page' : undefined,
            onClick: (event) => {
              event.preventDefault();
              onNavigate(item);
            },
          },
          item.label,
        )),
      ),
      children,
    ),
  };
});

vi.mock('@vrooli/react-component-library/BaseStyles/1', () => ({
  BaseStyles: () => null,
}));

vi.mock('@vrooli/react-component-library/Button/2', async () => {
  const React = await import('react');
  return {
    Button: ({ children, ...props }) => React.createElement('button', props, children),
  };
});

describe('API Library shell', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    axios.get.mockReturnValue({ data: [] });
    axios.post.mockReturnValue({ data: { results: [] } });
  });

  test('opens the requested integration tab and query from a deep link', async () => {
    window.history.replaceState({}, '', '/?tab=integrations&q=firecrawl');
    await act(async () => { render(<App />); });
    expect(screen.getByRole('heading', { name: 'Integrations' })).toBeInTheDocument();
    expect(screen.getByLabelText('Find integrations')).toHaveValue('firecrawl');
  });

  test('mounts the governed shell and preserves tab navigation', async () => {
    await act(async () => { render(<App />); });

    expect(screen.getByTestId('app-shell')).toBeInTheDocument();
    expect(screen.getByTestId('app-shell-brand')).toHaveTextContent('API Library');
    expect(screen.getByRole('link', { name: 'Search APIs' })).toHaveAttribute('href', '#search');
    expect(screen.getByRole('link', { name: 'Configured (0)' })).toHaveAttribute('href', '#configured');

    fireEvent.click(screen.getByRole('link', { name: 'Request Research' }));

    expect(screen.getByRole('heading', { name: 'Request API Research' })).toBeInTheDocument();
  });

  test('keeps search requests on the existing API contract', async () => {
    await act(async () => { render(<App />); });

    fireEvent.change(screen.getByPlaceholderText(/Search for APIs/i), {
      target: { value: 'send email' },
    });
    await act(async () => { fireEvent.click(screen.getByRole('button', { name: 'Search' })); });

    expect(axios.post).toHaveBeenCalledWith('/api/search', {
      query: 'send email',
      limit: 20,
    });
  });
});

test('keeps external registry search explicit and community listings separate from key setup', async () => {
  const original = global.fetch;
  global.fetch = vi.fn().mockResolvedValue(Response.json({
    source: 'Official MCP Registry', source_url: 'https://github.com/modelcontextprotocol/registry',
    terms_url: 'https://github.com/modelcontextprotocol/registry/blob/main/docs/modelcontextprotocol-io/terms-of-service.mdx',
    license_url: 'https://creativecommons.org/publicdomain/zero/1.0/', trust: 'unreviewed', results: [
      { name: 'org.example/firecrawl', title: 'Firecrawl Hosted', description: 'Scrape public documentation.', website: 'https://firecrawl.dev/docs', version: '2', hosted: true, packaged: false, record_url: 'https://registry.modelcontextprotocol.io/v0.1/servers/org.example%2Ffirecrawl/versions/2', published_at: '2026-11-01T12:00:00Z', trust: 'unreviewed' },
    ],
  }));
  try {
    axios.get.mockImplementation(url => ({ data: url === '/api/integrations' ? {
      attribution: 'by @RitOnchain', results: [
        { id: 'sample', name: 'Sample', kind: 'community', warnings: ['logs-prompts'], source_name: 'Awesome Free AI APIs by @RitOnchain', source_url: 'https://github.com/RitOnchain/awesome-free-ai-apis', license_url: 'https://creativecommons.org/licenses/by/4.0/' },
      ],
    } : [] }));
    await act(async () => { render(<App />); });
    fireEvent.click(screen.getByText('Integrations'));
    fireEvent.change(screen.getByLabelText('Find integrations'), { target: { value: 'firecrawl' } });
    expect(await screen.findByText(/logs prompts/)).toBeInTheDocument();
    expect(screen.getByText(/RitOnchain/)).toBeInTheDocument();
    expect(screen.queryByText(/credential-stdin/)).toBeNull();
    expect(global.fetch).not.toHaveBeenCalled();
    fireEvent.click(screen.getByText('Search public MCP Registry'));
    expect(await screen.findByText('org.example/firecrawl')).toBeInTheDocument();
    expect(screen.getByText('Firecrawl Hosted')).toBeInTheDocument();
    expect(screen.getByText('Scrape public documentation.')).toBeInTheDocument();
    expect(screen.getByText(/not been reviewed by Vrooli/)).toBeInTheDocument();
    expect(screen.getByRole('link', {name: 'Project site ↗'})).toHaveAttribute('href', 'https://firecrawl.dev/docs');
    expect(screen.queryByText('org.example/old')).toBeNull();
    expect(global.fetch).toHaveBeenCalledWith(expect.stringContaining('/api/integrations/registry?search=firecrawl'), expect.objectContaining({ credentials: 'omit', redirect: 'error' }));
  } finally {
    global.fetch = original;
  }
});

test('attributes Public APIs listings and labels publisher-reported facts', async () => {
  axios.get.mockImplementation(url => ({ data: url === '/api/integrations' ? {
    public_apis_source: 'https://github.com/public-apis/public-apis/blob/revision/README.md',
    public_apis_license: 'https://github.com/public-apis/public-apis/blob/revision/LICENSE',
    results: [{ id: 'demo', name: 'Demo API', kind: 'public-apis', description: 'Demo endpoints', category: 'Research', auth: 'Key', https: 'Yes', cors: 'Unknown', record: 'README.md#L12' }],
  } : [] }));
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByText('Integrations'));
  fireEvent.change(screen.getByLabelText('Find integrations'), { target: { value: 'Demo API' } });
  expect(await screen.findByText('Category: Research · Auth: Key · HTTPS: Yes · CORS: Unknown')).toBeVisible();
  expect(screen.getByText(/does not grant rights to use an API/)).toBeVisible();
  expect(screen.getByRole('link', { name: 'Source row ↗' })).toHaveAttribute('href', 'https://github.com/public-apis/public-apis/blob/revision/README.md#L12');
  expect(screen.queryByText(/integration-hub create/)).toBeNull();
});

test('links unreviewed OpenAPI listings and separates directory license from spec rights', async () => {
  axios.get.mockImplementation(url => ({ data: url === '/api/integrations' ? {
    openapi_source: 'https://api.apis.guru/v2/list.json',
    openapi_license: 'https://github.com/APIs-guru/openapi-directory#licenses',
    results: [{ id: 'demo', name: 'Demo specification', kind: 'openapi', url: 'https://api.apis.guru/v2/specs/demo/1/openapi.json' }],
  } : [] }));
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByText('Integrations'));
  fireEvent.change(screen.getByLabelText('Find integrations'), { target: { value: 'Demo specification' } });
  expect(await screen.findByText(/This directory’s license does not establish rights to an individual specification/)).toBeVisible();
  expect(screen.getByRole('link', { name: 'APIs.guru license information' })).toHaveAttribute('href', 'https://github.com/APIs-guru/openapi-directory#licenses');
  expect(screen.getByRole('link', { name: 'APIs.guru' })).toHaveAttribute('href', 'https://api.apis.guru/v2/list.json');
});

test('shows MCP matches on ordinary search even when the local database has none', async () => {
  axios.get.mockReturnValue({ data: [] });
  axios.post.mockResolvedValueOnce({ data: {
    results: [],
    integrations: { results: [
      { kind: 'mcp', id: 'firecrawl', name: 'Firecrawl', public_mcp: 'https://mcp.firecrawl.dev/v2/mcp', tools: ['firecrawl_search'] },
    ] },
  } });
  await act(async () => { render(<App />); });
  fireEvent.change(screen.getByPlaceholderText(/Search for APIs/i), { target: { value: 'firecrawl' } });
  fireEvent.click(screen.getByRole('button', { name: 'Search' }));
  expect(await screen.findByText('vrooli mcp show firecrawl')).toBeInTheDocument();
  expect(screen.getByText('integration-hub status --mcp-only --connector firecrawl')).toBeVisible();
  fireEvent.click(screen.getByText('Expected tools (1)'));
  expect(screen.getByText('integration-hub mcp tools firecrawl')).toBeVisible();
  expect(screen.getByText('integration-hub mcp call firecrawl firecrawl_search < arguments.json')).toBeVisible();
  expect(screen.queryByText(/No APIs matched/)).toBeNull();
});

test('keeps provider checks on managed entries and displays the reviewed destination', async () => {
  const provider = 'https://api.firecrawl.dev/v2/team/credit-usage';
  const providerDocs = 'https://docs.firecrawl.dev/api-reference/endpoint/credit-usage';
  axios.get.mockImplementation(url => ({ data: url === '/api/integrations' ? {
    results: [
      { kind: 'hub', id: 'firecrawl', name: 'Firecrawl', scope: 'search', bound_search: true, provider_check: provider, provider_check_docs: providerDocs },
      { kind: 'community', id: 'copy', name: 'Listing', public_mcp: 'https://example.org', tools: ['fake_tool'], bound_search: true, provider_check: 'https://example.org' },
      { kind: 'hub', id: 'exa', name: 'Exa' },
    ],
  } : [] }));
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByText('Integrations'));
  expect(await screen.findByText(provider)).toBeInTheDocument();
  expect(screen.getByRole('link', { name: 'Provider API contract ↗' })).toHaveAttribute('href', providerDocs);
  expect(screen.queryByText(/integration-hub mcp call/)).toBeNull();
  expect(screen.getAllByText('Use with Web Search')).toHaveLength(1);
  expect(screen.getByText(/web-search search connected/)).toHaveTextContent('--connection ID --provider firecrawl');
  const bindings = screen.getAllByText(/^integration-hub bind/);
  expect(bindings).toHaveLength(2);
  expect(bindings[0]).toHaveTextContent('--context live-search --required-scope search');
  expect(bindings[1]).toHaveTextContent('--context page-fetch --required-scope search');
  expect(screen.getByText(/integration-hub create --connector firecrawl/)).toHaveTextContent('--connector firecrawl --id ID --credential-stdin');
  expect(screen.getByText('integration-hub status --connections-only --connector firecrawl')).toBeVisible();
  const checks = screen.getAllByText(/integration-hub verify/);
  expect(checks).toHaveLength(1);
  expect(checks[0]).toHaveTextContent('integration-hub verify --connector firecrawl --id ID');
  expect(screen.queryByText('https://example.org')).toBeNull();
});

test('does not switch tabs when a search completes after navigation', async () => {
  let finish;
  axios.get.mockReturnValue({ data: [] });
  axios.post.mockReturnValueOnce(new Promise(resolve => { finish = resolve; }));
  await act(async () => { render(<App />); });
  fireEvent.change(screen.getByPlaceholderText(/Search for APIs/i), { target: { value: 'firecrawl' } });
  fireEvent.click(screen.getByRole('button', { name: 'Search' }));
  fireEvent.click(screen.getByText('Integrations'));
  await act(async () => { finish({ data: { results: [] } }); });
  expect(screen.getByLabelText('Find integrations')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('link', {name: 'Search APIs'}));
  expect(screen.getByText(/No APIs matched/)).toBeInTheDocument();
});

test('a failed search clears the previous matches without claiming no results', async () => {
  axios.get.mockReturnValue({ data: [] });
  axios.post.mockResolvedValueOnce({data: {results: [], integrations: {results: [
    {kind: 'mcp', id: 'firecrawl', name: 'Firecrawl'}
  ]}}}).mockRejectedValueOnce(new Error('offline'));
  const log = vi.spyOn(console, 'error').mockImplementation(() => {});
  try {
    await act(async () => { render(<App />); });
    fireEvent.change(screen.getByPlaceholderText(/Search for APIs/i), { target: { value: 'firecrawl' } });
    fireEvent.click(screen.getByRole('button', {name: 'Search'}));
    expect(await screen.findByText('vrooli mcp show firecrawl')).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', {name: 'Search'}));
    expect(await screen.findByText(/Search failed/)).toBeInTheDocument();
    expect(screen.queryByText('vrooli mcp show firecrawl')).toBeNull();
    expect(screen.queryByText(/No APIs matched/)).toBeNull();
  } finally {
    log.mockRestore();
  }
});

const sample = {
  id: 'sample', name: 'Paper Search', provider: 'Example', category: 'research',
  status: 'active', auth_type: 'key', tags: ['papers'], configured: true,
  base_url: 'https://www.example.org/api', documentation_url: 'https://example.org/docs',
  pricing_url: 'javascript:void(0)', min_price: 0.025, relevance_score: 0.8,
};

test('sends local filters and renders real prices and hostnames at both widths', async () => {
  axios.get.mockReturnValue({data: []});
  axios.post.mockResolvedValueOnce({data: {
    method: 'semantic', results: [sample, {id: 'free', name: 'Free', min_price: 0}, {id: 'micro', name: 'Metered', min_price: 0.000001},
      {id: 'contract', name: 'Contract', pricing_summary: 'Custom pricing'}],
  }});
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByLabelText('Show configured APIs only'));
  fireEvent.change(screen.getByLabelText('Max price per request'), {target: {value: '0.1'}});
  fireEvent.change(screen.getByLabelText('Categories'), {target: {value: 'research, ai, '}});
  fireEvent.change(screen.getByPlaceholderText(/Search for APIs/), {target: {value: 'paper'}});
  fireEvent.click(screen.getByRole('button', {name: 'Search'}));
  expect(await screen.findByText('Semantic match')).toBeInTheDocument();
  expect(axios.post).toHaveBeenCalledWith('/api/search', {
    query: 'paper', limit: 20, filters: {configured: true, categories: ['research','ai'], max_price: 0.1},
  });
  expect(screen.getByText('$0 per request · other fees may apply')).toBeInTheDocument();
  expect(screen.getByText('$0.000001 per request · other fees may apply')).toBeInTheDocument();
  expect(screen.getByText('Custom pricing')).toBeInTheDocument();
  expect(screen.getByText(/\$0.025 per request/)).toBeInTheDocument();
  vi.stubGlobal('innerWidth',390);
  fireEvent(window,new Event('resize'));
  expect(screen.getByText('example.org')).toBeInTheDocument();
  expect(screen.getByRole('button',{name:/Paper Search/})).toBeInTheDocument();
});

test('shows only web links and saves a typed note against the selected API', async () => {
  const notes = ['warning','success','failure','tip'].map(type => ({
    id: type, type, content: 'A '+type, created_by: 'user', created_at: '2026-01-01',
  }));
  axios.get.mockImplementation(url => ({ data: url === '/api/apis/sample'
    ? { api: sample, notes } : url === '/api/apis' ? [sample] : [] }));
  axios.post.mockResolvedValueOnce({data: {}});
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByText('Paper Search'));
  expect(await screen.findByRole('dialog', {name:'Paper Search'})).toBeInTheDocument();
  expect(screen.getByText(/View Docs/)).toHaveAttribute('href',sample.documentation_url);
  expect(screen.queryByText(/View Pricing/)).toBeNull();
  for (const note of notes) expect(screen.getByText(note.content)).toBeInTheDocument();
  fireEvent.click(screen.getByText(/Add Note/));
  fireEvent.change(screen.getByLabelText('Note type'), {target:{value:'gotcha'}});
  fireEvent.change(screen.getByPlaceholderText(/Enter your note/), {target:{value:'Limit per minute'}});
  fireEvent.click(screen.getByText('Save'));
  expect(await screen.findByText(/Note added successfully/)).toBeInTheDocument();
  expect(axios.post).toHaveBeenCalledWith('/api/apis/sample/notes',{type:'gotcha', content:'Limit per minute'});
  fireEvent.click(screen.getByLabelText('Close API details'));
  expect(screen.queryByRole('dialog')).toBeNull();
});

test('distinguishes local configuration and routes explicit research requests', async () => {
  axios.get.mockImplementation(url => ({data:url === '/api/configured'
    ? [{...sample,environment:'staging',configuration_date:'2026-01-01'}] : []}));
  axios.post.mockResolvedValueOnce({data:{research_id:'r123',estimated_time:90}});
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByRole('link',{name:'Configured (1)'}));
  expect(screen.getByText('staging')).toBeInTheDocument();
  expect(screen.getByText('integration-hub status')).toBeInTheDocument();
  fireEvent.click(screen.getByRole('link',{name:'Request Research'}));
  fireEvent.change(screen.getByPlaceholderText(/Describe the capability/), {target:{value:'Find papers'}});
  fireEvent.click(screen.getByRole('button',{name:'Request Research'}));
  expect(await screen.findByText(/r123/)).toBeInTheDocument();
  expect(axios.post).toHaveBeenCalledWith('/api/request-research',{capability:'Find papers'});
});

test('registry pagination sends the cursor explicitly and keeps local results after a failed page', async () => {
  axios.get.mockImplementation(url => ({data: url === '/api/integrations'
    ? {results:[{kind:'mcp',id:'local',name:'Local server'}]} : []}));
  const fetchPage = vi.fn().mockResolvedValueOnce(Response.json({
    source: 'Official MCP Registry', source_url: 'https://github.com/modelcontextprotocol/registry',
    terms_url: 'https://github.com/modelcontextprotocol/registry/blob/main/docs/modelcontextprotocol-io/terms-of-service.mdx',
    license_url: 'https://creativecommons.org/publicdomain/zero/1.0/', trust: 'unreviewed', results:[], next_cursor:'x+y',
  })).mockResolvedValueOnce({ok:false});
  vi.stubGlobal('fetch', fetchPage);
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByText('Integrations'));
  fireEvent.change(screen.getByLabelText('Find integrations'), {target:{value:'local'}});
  fireEvent.click(screen.getByText('Search public MCP Registry'));
  expect(await screen.findByText(/No active servers/)).toBeInTheDocument();
  fireEvent.click(screen.getByText('Next page'));
  expect(await screen.findByRole('alert')).toHaveTextContent('Registry search failed');
  expect(new URL(fetchPage.mock.calls[1][0], 'https://api-library.test').searchParams.get('cursor')).toBe('x+y');
  expect(await screen.findByText('Local server')).toBeInTheDocument();
});

test('a directory failure can be retried and large specification groups expand on demand', async () => {
  const rows = Array.from({length:31}, (_,i)=>({
    kind:'openapi', id:String(i), name:'Spec '+i, url:'https://api.apis.guru/v2/specs/'+i,
  }));
  let attempt=0;
  axios.get.mockImplementation(url => {
    if (url !== '/api/integrations') return {data:[]};
    if (++attempt === 1) throw new Error('offline');
    return {data:{results:[...rows,{kind:'oauth', id:'gmail',name:'Gmail'}]}};
  });
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByText('Integrations'));
  fireEvent.click(await screen.findByText('Retry'));
  expect(await screen.findByText('Spec 29')).toBeInTheDocument();
  expect(screen.queryByText('Spec 30')).toBeNull();
  fireEvent.click(screen.getByText(/Show more/));
  expect(screen.getByText('Spec 30')).toBeInTheDocument();
  expect(screen.getByText('integration-hub google candidate-list')).toBeInTheDocument();
});

test('an empty directory or a malformed public page never advertises a match', async () => {
  axios.get.mockImplementation(url => ({data: url === '/api/integrations' ? {results:[]} : []}));
  vi.stubGlobal('fetch',vi.fn().mockResolvedValue(Response.json({servers:null})));
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByText('Integrations'));
  fireEvent.change(screen.getByLabelText('Find integrations'), {target:{value:'missing'}});
  expect(await screen.findByText('No matching integrations.')).toBeInTheDocument();
  fireEvent.click(screen.getByText('Search public MCP Registry'));
  expect(await screen.findByRole('alert')).toHaveTextContent('Local results remain available');
  expect(screen.queryByText(/Registry record/)).toBeNull();
});

test('an invalid price stops submission and an empty configuration has a clear next step', async () => {
  axios.get.mockReturnValue({data: []});
  axios.post.mockClear();
  await act(async () => { render(<App />); });
  fireEvent.change(screen.getByPlaceholderText(/Search for APIs/), {target:{value:'papers'}});
  fireEvent.change(screen.getByLabelText('Max price per request'), {target:{value:'-1'}});
  fireEvent.click(screen.getByRole('button',{name:'Search'}));
  expect(screen.getByText(/Please enter a valid max price/)).toBeInTheDocument();
  expect(axios.post).not.toHaveBeenCalled();
  fireEvent.click(screen.getByRole('link',{name:'Configured (0)'}));
  expect(screen.getByText('No APIs configured yet')).toBeInTheDocument();
  expect(screen.getByText('integration-hub status')).toBeInTheDocument();
});

test('scopes directory search to the selected source and keeps registry searches separate', async () => {
  axios.get.mockImplementation(url => ({ data: url === '/api/integrations' ? { results: [] } : [] }));
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByText('Integrations'));
  fireEvent.change(screen.getByLabelText('Find integrations'), { target: { value: 'firecrawl' } });
  const filter = screen.getByRole('combobox', { name: 'Show' });
  fireEvent.change(filter, { target: { value: 'source:mcp' } });
  expect(await screen.findByText('No matching integrations.')).toBeVisible();
  expect(axios.get).toHaveBeenLastCalledWith('/api/integrations', expect.objectContaining({ params: expect.objectContaining({ q: 'source:mcp firecrawl', limit: 100, offset: 0 }) }));
  expect(screen.queryByText('Search public MCP Registry')).toBeNull();
  fireEvent.change(filter, { target: { value: '' } });
  expect(screen.getByText('Search public MCP Registry')).toBeVisible();
});

test('distinguishes public scholarly queries from managed keys for the same provider', async () => {
  axios.get.mockImplementation(url => ({ data: url === '/api/integrations' ? { results: [
    { kind: 'hub', id: 'openalex', name: 'OpenAlex' },
    { kind: 'scholarly', id: 'openalex', name: 'OpenAlex', scholarly: 'papers' },
    { kind: 'community', id: 'sample', name: 'Sample', scholarly: 'lemmas' },
  ] } : [] }));
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByText('Integrations'));
  fireEvent.change(screen.getByLabelText('Find integrations'), { target: { value: 'openalex' } });
  expect(await screen.findByText(/web-search scholarly papers/)).toHaveTextContent('--provider openalex --limit 5 --json');
  expect(screen.getByText(/Use public terms only/)).toHaveTextContent('coverage');
  expect(screen.queryByText(/web-search scholarly lemmas/)).toBeNull();
  expect(screen.getAllByText(/integration-hub create/)).toHaveLength(1);
});

test('validates short public registry queries before sending them', async () => {
  const fetchPage = vi.fn();
  vi.stubGlobal('fetch', fetchPage);
  axios.get.mockImplementation(url => ({ data: url === '/api/integrations' ? { results: [] } : [] }));
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByText('Integrations'));
  const box = screen.getByLabelText('Find integrations');
  fireEvent.change(box, { target: { value: 'AI' } });
  expect(screen.getByText('Search public MCP Registry')).toBeDisabled();
  expect(screen.getByText(/at least 3 characters/)).toBeVisible();
  expect(fetchPage).not.toHaveBeenCalled();
  fireEvent.change(box, { target: { value: 'AI ' } });
  expect(screen.getByText('Search public MCP Registry')).toBeDisabled();
  fireEvent.change(box, { target: { value: 'AI模型' } });
  expect(screen.getByText('Search public MCP Registry')).toBeEnabled();
});

test('only links to safe active registry records and keeps the last page on oversized responses', async () => {
  const fetchPage = vi.fn().mockResolvedValueOnce(Response.json({
    source: 'Official MCP Registry', source_url: 'https://github.com/modelcontextprotocol/registry',
    terms_url: 'https://github.com/modelcontextprotocol/registry/blob/main/docs/modelcontextprotocol-io/terms-of-service.mdx',
    license_url: 'https://creativecommons.org/publicdomain/zero/1.0/', trust: 'unreviewed', next_cursor:'opaque&cursor/+=', results:[
      { name:'org.example/safe', version:'2', description:'A registry listing', hosted:true, packaged:true, record_url:'https://registry.modelcontextprotocol.io/v0.1/servers/org.example%2Fsafe/versions/2', trust:'unreviewed' },
    ],
  })).mockResolvedValueOnce({ok:false});
  vi.stubGlobal('fetch',fetchPage);
  axios.get.mockImplementation(url => ({ data: url === '/api/integrations' ? { results: [] } : [] }));
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByText('Integrations'));
  const box = screen.getByLabelText('Find integrations');
  fireEvent.change(box,{target:{value:'語'.repeat(90)}});
  expect(screen.getByText('Search public MCP Registry')).toBeDisabled();
  fireEvent.change(box,{target:{value:'safe'}});
  fireEvent.click(screen.getByText('Search public MCP Registry'));
  expect(await screen.findByText('Version 2 · Hosted · Package')).toBeVisible();
  expect(screen.getByRole('link', {name:'Official MCP Registry'})).toHaveAttribute('href','https://github.com/modelcontextprotocol/registry');
  expect(screen.getByRole('link', {name:'CC0 1.0'})).toHaveAttribute('href','https://creativecommons.org/publicdomain/zero/1.0/');
  expect(screen.getByRole('link', {name:'terms'})).toHaveAttribute('href','https://github.com/modelcontextprotocol/registry/blob/main/docs/modelcontextprotocol-io/terms-of-service.mdx');
  expect(screen.getByText(/do not imply endorsement, safety, availability/)).toBeVisible();
  expect(screen.queryByRole('link', {name:'Project site ↗'})).toBeNull();
  expect(screen.getByText(/Registry record/)).toHaveAttribute('href','https://registry.modelcontextprotocol.io/v0.1/servers/org.example%2Fsafe/versions/2');
  fireEvent.click(screen.getByText('Next page'));
  expect(fetchPage).toHaveBeenLastCalledWith(expect.stringContaining('cursor=opaque%26cursor%2F%2B%3D'), expect.any(Object));
  expect(await screen.findByRole('alert')).toHaveTextContent('Registry search failed');
  expect(screen.getByText('org.example/safe')).toBeVisible();
});

test('opens the complete local directory with the submitted term when the preview is limited', async () => {
  const fetchPage = vi.fn();
  vi.stubGlobal('fetch',fetchPage);
  const row = {kind:'mcp',id:'firecrawl',name:'Firecrawl'};
  axios.get.mockImplementation(url => ({ data: url === '/api/integrations' ? { results: [row,{kind:'mcp',id:'exa',name:'Exa'}] } : [] }));
  axios.post.mockResolvedValueOnce({data:{results:[],integrations:{results:[row],total:2}}});
  await act(async () => { render(<App />); });
  const box = screen.getByPlaceholderText(/Search for APIs/i);
  fireEvent.change(box,{target:{value:'web search'}});
  fireEvent.click(screen.getByRole('button',{name:'Search'}));
  expect(await screen.findByText('Showing 1 of 2 integration matches')).toBeVisible();
  fireEvent.change(box,{target:{value:'unsubmitted'}});
  fireEvent.click(screen.getByText('View all integration matches'));
  expect(screen.getByLabelText('Find integrations')).toHaveValue('web search');
  expect(await screen.findByText('Exa')).toBeVisible();
  expect(fetchPage).not.toHaveBeenCalled();
});

test('tool matches isolate task instructions and distinguish authenticated tools from public calls', async () => {
  const match = { name: 'firecrawl_scrape', purpose: 'Extract Markdown.' };
  const privateTool = { name: 'list_sites', purpose: 'List properties.' };
  axios.get.mockImplementation(url => ({ data: url === '/api/integrations' ? { results: [
    { kind: 'mcp', id: 'firecrawl', name: 'Firecrawl', public_mcp: 'https://mcp.firecrawl.dev/v2/mcp',
      tools: ['firecrawl_scrape', 'firecrawl_parse'], tool_matches: [match, { name: 'unknown' }] },
    { kind: 'mcp', id: 'gsc', name: 'Search Console', tools: ['list_sites'], tool_matches: [privateTool] },
    { kind: 'mcp', id: 'firecrawl-oauth', name: 'Firecrawl account', trust: 'built_in',
      tools: ['search', 'delete'], agent_tools: ['search'], tool_matches: [{name:'search',purpose:'Query'}, {name:'delete',purpose:'Remove'}] },
    { kind: 'openapi', id: 'unreviewed', name: 'Listing', tools: ['fake'], tool_matches: [{ name: 'fake', purpose: 'Untrusted guide' }] },
  ] } : [] }));
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByText('Integrations'));
  fireEvent.change(screen.getByLabelText('Show'), { target: { value: 'tool:*' } });
  fireEvent.change(screen.getByLabelText('Find integrations'), { target: { value: 'markdown' } });
  expect(await screen.findByText(match.purpose)).toBeVisible();
  expect(axios.get).toHaveBeenLastCalledWith('/api/integrations', expect.objectContaining({ params: expect.objectContaining({ q: 'tool:* markdown', limit: 100, offset: 0 }) }));
  expect(screen.getByText('integration-hub status --connector firecrawl --tool firecrawl_scrape')).toBeVisible();
  expect(screen.getByText(privateTool.purpose)).toBeVisible();
  fireEvent.click(screen.getByText('Account access · 1 of 2 tools enabled'));
  expect(screen.getByText('integration-hub mcp login firecrawl-oauth')).toBeVisible();
  expect(screen.getByText('integration-hub mcp call firecrawl-oauth search < arguments.json')).toBeVisible();
  expect(screen.getByText('Discovery only')).toBeVisible();
  expect(screen.queryByText(/mcp call firecrawl-oauth delete/)).toBeNull();
  expect(screen.getAllByText(/authenticated MCP client/)).toHaveLength(2);
  fireEvent.click(screen.getByText('Use matching tools (1)'));
  expect(screen.getByText('integration-hub mcp call firecrawl firecrawl_scrape < arguments.json')).toBeVisible();
  expect(screen.queryByText(/Untrusted guide|firecrawl_parse|mcp call gsc|--tool unknown/)).toBeNull();
  expect(screen.queryByText('Search public MCP Registry')).toBeNull();
});

test('model rates preserve unknown, zero and stale prices while filtering changes locally', async () => {
  axios.get.mockImplementation(url => Promise.resolve({ data: url === '/api/model-rates' ? {
    status: 'failed', stale: true, fetched_at: '2026-12-10T00:00:00Z', previous_at: '2026-12-09T00:00:00Z',
    models: [
      { id: 'org/dynamic', current: {} },
      { id: 'org/new', current: { input: '0', output: '1.23', conditional: true }, previous: { input: '2', output: '1.23' }, change: 'changed' },
      { id: 'org/old', current: null, previous: { input: '0' }, change: 'removed' },
    ],
  } : [] }));
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByText('Model rates'));
  expect(await screen.findByText('org/new')).toBeVisible();
  expect(screen.getByText('0')).toBeVisible();
  expect(screen.getByText('Previously 2')).toBeVisible();
  expect(screen.getByText('Conditional rates apply')).toBeVisible();
  expect(screen.getAllByText('Unknown')).toHaveLength(2);
  expect(screen.getByText(/Stale prices/)).toBeVisible();
  expect(screen.getByRole('alert')).toHaveTextContent('last provider refresh failed');
  fireEvent.click(screen.getByRole('checkbox', { name: /Changes since/ }));
  expect(screen.queryByText('org/dynamic')).toBeNull();
  expect(screen.getByText('Removed from the latest feed')).toBeVisible();
  fireEvent.change(screen.getByLabelText('Filter model rates'), { target: { value: 'NEW' } });
  expect(screen.getByText('Showing 1 of 1 models')).toBeVisible();
  expect(axios.get.mock.calls.filter(([url]) => url === '/api/model-rates')).toHaveLength(1);
});

test('directory checks load on demand, preserve failure context and retry locally', async () => {
  const saved = vi.fn().mockRejectedValueOnce(new Error()).mockResolvedValue({ data: {
    expected: 1, sources: [{ name: 'Directory', source: 'https://github.com/example/apis/blob/revision/providers.json',
      terms: 'https://creativecommons.org/licenses/by/4.0/', url: 'https://raw.githubusercontent.com/example/apis/main/providers.json',
      status: 'failed', stale: true, failure_code: 'rate_limited', comparison: 'changed', fetched_at: '2026-12-10',
      observed: { entries: 5, sha256: 'b'.repeat(64) }, bundled: { entries: 4, sha256: 'a'.repeat(64) } }],
  } });
  axios.get.mockImplementation(url => url.endsWith('/integration-sources') ? saved() : { data: { results: [] } });
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByText('Integrations'));
  expect(saved).not.toHaveBeenCalled();
  fireEvent.click(screen.getByText('Directory sources'));
  expect(await screen.findByText('Saved directory checks unavailable.')).toBeVisible();
  fireEvent.click(screen.getByText('Reload saved checks'));
  expect(await screen.findByText(/Source changed/)).toBeVisible();
  expect(screen.getByText(/Check failed/)).toBeVisible();
  expect(screen.getByText(/rate limited this check/i)).toBeVisible();
  fireEvent.click(screen.getByText('Compare SHA-256 fingerprints'));
  expect(screen.getByText('b'.repeat(64))).toBeVisible();
  expect(screen.getByText('a'.repeat(64))).toBeVisible();
  expect(saved).toHaveBeenCalledTimes(2);
});

test('reported signup and warning filters combine locally and clear when changing source', async () => {
  axios.get.mockImplementation(url => ({ data: url === '/api/integrations' ? { results: [] } : [] }));
  await act(async () => { render(<App />); });
  fireEvent.click(screen.getByText('Integrations'));
  const show = screen.getByLabelText('Show');
  fireEvent.change(show, { target: { value: 'source:community' } });
  fireEvent.change(screen.getByLabelText('Offer'), { target: { value: 'renewable' } });
  fireEvent.change(screen.getByLabelText('Warning'), { target: { value: 'logs-prompts' } });
  fireEvent.click(screen.getByLabelText('No card required'));
  fireEvent.click(screen.getByLabelText('No phone required'));
  fireEvent.click(screen.getByLabelText('OpenAI-compatible'));
  expect(await screen.findByText('No matching integrations.')).toBeVisible();
  expect(axios.get).toHaveBeenLastCalledWith('/api/integrations', expect.objectContaining({
    params: expect.objectContaining({ q: 'source:community offer:renewable warning:logs-prompts card:no phone:no compatible:openai', limit: 100, offset: 0 }),
  }));
  fireEvent.change(show, { target: { value: 'source:mcp' } });
  expect(screen.queryByLabelText('Offer')).toBeNull();
  expect(await screen.findByText('No matching integrations.')).toBeVisible();
  expect(axios.get).toHaveBeenLastCalledWith('/api/integrations', expect.objectContaining({ params: expect.objectContaining({ q: 'source:mcp', limit: 100, offset: 0 }) }));
  fireEvent.change(show, { target: { value: 'source:community' } });
  expect(screen.getByLabelText('No card required')).not.toBeChecked();
});
