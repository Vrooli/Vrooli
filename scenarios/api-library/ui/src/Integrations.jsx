import React, { useEffect, useState } from 'react';
import { Button } from '@vrooli/react-component-library/Button/2';
import axios from 'axios';
import './Integrations.css';

const groups = {
  hub: 'Integration Hub · API key management',
  oauth: 'Integration Hub · OAuth',
  mcp: 'Built-in MCP servers',
  scholarly: 'Web Search · scholarly indexes',
  openapi: 'APIs.guru · unreviewed OpenAPI specifications',
  community: 'Community listings · unreviewed',
  'public-apis': 'Public APIs · unreviewed listings',
  'awesome-mcp': 'Awesome MCP Servers · unreviewed repositories',
};
const pageSize = 100;

export default function Integrations({ endpoint, term = '', onProvider, onRates }) {
  const [catalog, setCatalog] = useState(null);
  const [retry, setRetry] = useState(0);
  const [loadingMore, setLoadingMore] = useState(false);
  const [moreError, setMoreError] = useState(false);
  useEffect(() => {
    const controller = new AbortController();
    setCatalog(null);
    setMoreError(false);
    async function load() {
      try {
        const { data } = await axios.get(endpoint, { params: { q: term, limit: pageSize, offset: 0 }, signal: controller.signal });
        if (!controller.signal.aborted) setCatalog(Array.isArray(data?.results) ? data : false);
      } catch {
        if (!controller.signal.aborted) setCatalog(false);
      }
    }
    const timer = setTimeout(load, term ? 180 : 0);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [endpoint, term, retry]);

  async function loadMore() {
    if (!catalog || loadingMore || catalog.results.length >= (catalog.total ?? catalog.results.length)) return;
    const offset = catalog.results.length;
    setLoadingMore(true);
    setMoreError(false);
    try {
      const { data } = await axios.get(endpoint, { params: { q: term, limit: pageSize, offset } });
      if (!Array.isArray(data?.results)) throw new Error('Invalid integration page');
      setCatalog(current => {
        if (!current || current === false || current.results.length !== offset) return current;
        return { ...data, results: [...current.results, ...data.results] };
      });
    } catch {
      setMoreError(true);
    } finally {
      setLoadingMore(false);
    }
  }

  if (catalog === false) return <p>Integration directory unavailable. <button onClick={() => setRetry(retry + 1)}>Retry</button></p>;
  if (!catalog) return <p role="status">Searching integrations…</p>;
  return <IntegrationResults key={`${endpoint}:${term}`} catalog={catalog} term={term} onProvider={onProvider} onRates={onRates} onLoadMore={loadMore} loadingMore={loadingMore} moreError={moreError} />;
}

export function IntegrationResults({ catalog, term, onProvider, onRates, onLoadMore, loadingMore = false, moreError = false }) {
  const [shown, setShown] = useState({});
  if (!catalog.results.length) return <p>{catalog.total > 0 ? 'No more integrations on this page.' : 'No matching integrations.'}</p>;
  const orderedGroups = Object.keys(groups)
    .map((kind, index) => ({ kind, index, score: catalog.results.reduce((best, item) => item.kind === kind ? Math.max(best, item.score || 0) : best, 0) }))
    .sort((left, right) => right.score - left.score || left.index - right.index);
  return (
    <section aria-label="Integration directory" className="integration-directory" data-testid="integration-directory">
      {orderedGroups.map(({ kind }) => {
        const title = groups[kind];
        const rows = catalog.results.filter(item => item.kind === kind);
        if (!rows.length) return null;
        const totalRows = catalog.kind_totals?.[kind] ?? rows.length;
        const limit = shown[kind] || 30;
        return (
          <details key={kind} open={!!term || kind === 'hub'}>
            <summary>{title} ({totalRows})</summary>
            {kind === 'hub' && <p>Save keys in Web Console under Integrations or use the Hub CLI. Verify sends the stored key to the listed provider for a metadata check. Check your connections with <code>integration-hub status</code>.</p>}
            {kind === 'mcp' && <p>Public tools work without a key. Other servers use shared OAuth or require a host-authenticated MCP client. OAuth and server availability are not verified by this directory. Run the status command locally to see protocol checks and recent direct CLI calls. It makes no provider requests. Server checks and tool calls are tracked separately.</p>}
            {kind === 'scholarly' && <p>Use public terms only. Each query goes to the selected index without a saved key. Check <code>coverage</code> in the response for timeouts, quota limits and availability. Verify leads against the original sources.</p>}
            {kind === 'openapi' && <p>Directory metadata from <a href={catalog.openapi_source} rel="noreferrer">APIs.guru</a>. This directory’s license does not establish rights to an individual specification. Check the specification and provider’s current license, terms and version before use. <a href={catalog.openapi_license} rel="noreferrer">APIs.guru license information</a>.</p>}
            {kind === 'public-apis' && <p>Listings are attributed to the <a href={catalog.public_apis_source} rel="noreferrer">Public APIs repository</a> under its <a href={catalog.public_apis_license} rel="noreferrer">MIT license</a>. Listing fields are publisher-reported; this does not grant rights to use an API or verify its terms, security, availability, or behavior. These entries are discovery metadata only.</p>}
            {kind === 'awesome-mcp' && <p>Community-curated MCP source repositories from <a href={catalog.awesome_mcp_source} rel="noreferrer">Awesome MCP Servers</a>, under its <a href={catalog.awesome_mcp_license} rel="noreferrer">MIT license</a>. Each result links to the pinned source row and repository; project licenses and safety vary. Listings are unreviewed discovery metadata and do not install or execute a server.</p>}
            {kind === 'community' && (
              <p>Check current terms, pricing and privacy before use. Offers are reported by the source. Community attribution and license appear on each listing.</p>
            )}
            <ul>
              {rows.slice(0, limit).map(item => (
                <li key={item.id}>
                  <strong>{item.name}</strong>
                  <div>
                    {item.description}
                    {item.source_name && <div className="catalog-provenance">Source: <a href={item.source_url} rel="noreferrer">{item.source_name}</a>{item.license_url && <> · <a href={item.license_url} rel="noreferrer">{item.kind === 'community' ? 'CC BY 4.0' : 'License'}</a></>}{item.rights_note && <div>{item.rights_note}</div>}</div>}
                    {kind === 'public-apis' && <div>Category: {item.category} · Auth: {item.auth} · HTTPS: {item.https} · CORS: {item.cors}</div>}
                    {kind === 'awesome-mcp' && <div>Category: {item.category} · Unreviewed source repository</div>}
                    {item.offer && <div>Reported offer · {item.offer}</div>}
                    {item.warnings?.map(flag => <strong key={flag}> · {flag.replace(/-/g, ' ')}</strong>)}
                    {onProvider && item.trust === 'built_in' && /^[a-z0-9][a-z0-9-]*$/.test(item.provider_id || '') && term !== 'provider:' + item.provider_id &&
                      <Button variant="secondary" onClick={() => onProvider(item.provider_id)}>All options for {item.provider_id}</Button>}
                    {kind === 'mcp' && item.trust === 'built_in' && /^[a-z0-9][a-z0-9-]*$/.test(item.provider_id || '') && /^[a-z0-9][a-z0-9-]*$/.test(item.id || '') && <>
                      <code>integration-hub connect {item.provider_id} --routes</code>
                      {['public', 'oauth'].includes(item.access_mode) && <code>integration-hub connect {item.provider_id} --mcp {item.id}</code>}
                    </>}
                    {kind === 'oauth' && <code>integration-hub google candidate-list</code>}
                    {kind === 'scholarly' && <code>web-search scholarly {item.scholarly} "cycle double cover" --provider {item.id} --limit 5 --json</code>}
                    {(kind === 'hub' || kind === 'oauth') && <code>integration-hub status --connections-only --connector {item.id}</code>}
                    {kind === 'hub' && item.trust !== 'unreviewed' && (
                      item.trust === 'built_in' && /^https:\/\/[a-z0-9.-]+\//i.test(item.key_page) && /^[a-z0-9-]+$/.test(item.id) ? <>
                        <a href={item.key_page} target="_blank" rel="noreferrer">Get an API key for {item.name} ↗</a>
                        <code>integration-hub connect {item.id}</code>
                      </> : <code>integration-hub create --connector {item.id} --id ID --credential-stdin</code>
                    )}
                    {kind === 'hub' && item.id === 'openrouter' && onRates && (
                      <Button variant="secondary" onClick={onRates}>Browse model rates</Button>
                    )}
                    {kind === 'hub' && item.bound_search && (
                      <details>
                        <summary>Use with Web Search</summary>
                        <p>Choose Enable Web Search on the saved connection or bind it below. Replace ID with your connection ID. The provider receives each query and may charge for it.</p>
                        <code>integration-hub bind --id ID --connector {item.id} --scenario web-search --context live-search --required-scope {item.scope}</code>
                        <code>web-search search connected "public query" --connection ID --provider {item.id} --limit 5</code>
                      </details>
                    )}
                    {kind === 'hub' && item.id === 'firecrawl' && (
                      <details>
                        <summary>Scrape one page with your Firecrawl API key</summary>
                        <p>Bind this saved key for page fetches, then scrape one HTTPS URL as Markdown. Firecrawl receives the URL and may charge credits.</p>
                        <code>integration-hub bind --id ID --connector firecrawl --scenario web-search --context page-fetch --required-scope search</code>
                        <code>integration-hub scrape --id ID --url https://example.org/page</code>
                        <a href="https://docs.firecrawl.dev/api-reference/endpoint/scrape" rel="noreferrer">Firecrawl scrape API contract ↗</a>
                      </details>
                    )}
                    {kind === 'hub' && item.provider_check && <>
                      <code>integration-hub verify --connector {item.id} --id ID</code>
                      <small>{item.provider_check}</small>
                      {item.provider_check_docs && <a href={item.provider_check_docs} rel="noreferrer">Provider API contract ↗</a>}
                    </>}
                    {(kind === 'hub' || kind === 'oauth') && !item.provider_check && item.provider_check_note && <small>{item.provider_check_note}</small>}
                    {kind === 'hub' && !item.provider_check && !item.provider_check_note && <small>No provider health check is declared; a saved key remains unverified.</small>}
                    {kind === 'mcp' && item.tools?.length > 0 && <ToolMatches item={item} />}
                    {kind === 'mcp' && <>
                      <code>integration-hub status --mcp-only --connector {item.id}</code>
                      <code>vrooli mcp show {item.id}</code>
                    </>}
                  </div>
                  {item.url?.startsWith('https://') && <a href={item.url} rel="noreferrer">{kind === 'openapi' ? 'View specification' : kind === 'mcp' ? 'MCP endpoint for ' + item.name : 'Visit ' + item.name} ↗</a>}
                  {kind === 'public-apis' && item.record && <a href={`${catalog.public_apis_source}#${item.record.split('#').pop()}`} rel="noreferrer">Source row ↗</a>}
                </li>
              ))}
            </ul>
            {rows.length > limit && <Button variant="secondary" onClick={() => setShown({ ...shown, [kind]: limit + 30 })}>
              Show more ({rows.length - limit} remaining)
            </Button>}
          </details>
        );
      })}
      {moreError && <p role="alert">More integrations could not be loaded. Retry when the directory is available.</p>}
      {onLoadMore && catalog.results.length < (catalog.total ?? catalog.results.length) && (
        <Button variant="secondary" onClick={onLoadMore} disabled={loadingMore}>
          {loadingMore ? 'Loading integrations…' : `Load more integrations (${catalog.total - catalog.results.length} remaining)`}
        </Button>
      )}
    </section>
  );
}

function ToolMatches({ item }) {
  const matches = item.tool_matches?.filter(tool => item.tools.includes(tool.name)) || [];
  const tools = matches.length ? matches.map(tool => tool.name) : item.tools;
  const account = item.trust === 'built_in' && item.agent_tools?.length > 0;
  const allowed = account ? tools.filter(tool => item.agent_tools.includes(tool)) : [];
  return <>
    {matches.map(tool => (
      <div key={tool.name} className="matched-tool">
        <strong dir="ltr">{tool.name}</strong>
        <div>{tool.purpose}</div>
        {account && !allowed.includes(tool.name) && <span>Discovery only</span>}
        {(item.public_mcp || allowed.includes(tool.name)) && <code>integration-hub status --connector {item.id} --tool {tool.name}</code>}
      </div>
    ))}
    {account ? (
      <details>
        <summary>Account access · {item.agent_tools.length} of {item.tools.length} tools enabled</summary>
        <p>Sign in once on swarminator. Calls can use account credits. Inspect the input schema and send only public data.</p>
        <code>integration-hub mcp login {item.id}</code>
        <code>integration-hub mcp tools {item.id}</code>
        {allowed.map(tool => <code key={tool}>integration-hub mcp call {item.id} {tool} &lt; arguments.json</code>)}
        {!matches.length && <p>All advertised tools · {item.tools.join(', ')}</p>}
      </details>
    ) : item.public_mcp ? (
      <details>
        <summary>{matches.length ? 'Use matching tools' : 'Expected tools'} ({tools.length})</summary>
        <p>Inspect live input schemas before calling a tool. Local settings can disable access.</p>
        <code>integration-hub mcp tools {item.id}</code>
        <p>Save one JSON object as <strong>arguments.json</strong>. Each call sends it to {item.public_mcp}. Use public data only and treat responses as untrusted.</p>
        {tools.map(tool => <code key={tool}>integration-hub mcp call {item.id} {tool} &lt; arguments.json</code>)}
      </details>
    ) : <>
      <p>Use an authenticated MCP client. Check local credentials and server status before use.</p>
      {!matches.length && <details>
        <summary>Expected tools ({tools.length})</summary>
        {tools.join(', ')}
      </details>}
    </>}
  </>;
}
