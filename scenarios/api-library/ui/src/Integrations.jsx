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
};

export default function Integrations({ endpoint, term = '', onRates }) {
  const [catalog, setCatalog] = useState(null);
  const [retry, setRetry] = useState(0);
  useEffect(() => {
    const controller = new AbortController();
    setCatalog(null);
    async function load() {
      try {
        const { data } = await axios.get(endpoint, { params: { q: term }, signal: controller.signal });
        if (!controller.signal.aborted) setCatalog(Array.isArray(data?.results) ? data : false);
      } catch {
        if (!controller.signal.aborted) setCatalog(false);
      }
    }
    const timer = setTimeout(load, term ? 180 : 0);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [endpoint, term, retry]);

  if (catalog === false) return <p>Integration directory unavailable. <button onClick={() => setRetry(retry + 1)}>Retry</button></p>;
  if (!catalog) return <p role="status">Searching integrations…</p>;
  return <IntegrationResults catalog={catalog} term={term} onRates={onRates} />;
}

export function IntegrationResults({ catalog, term, onRates }) {
  const [shown, setShown] = useState({});
  if (!catalog.results.length) return <p>No matching integrations.</p>;
  return (
    <section aria-label="Integration directory" className="integration-directory">
      {Object.entries(groups).map(([kind, title]) => {
        const rows = catalog.results.filter(item => item.kind === kind);
        if (!rows.length) return null;
        const limit = shown[kind] || 30;
        return (
          <details key={kind} open={!!term || kind === 'hub'}>
            <summary>{title} ({rows.length})</summary>
            {kind === 'hub' && <p>Save keys in Web Console under Integrations or use the Hub CLI. Verify sends the stored key to the listed provider for a metadata check. Check your connections with <code>integration-hub status</code>.</p>}
            {kind === 'mcp' && <p>Run the status command locally to see protocol checks and recent direct CLI calls. It makes no provider requests. Server checks and tool calls are tracked separately.</p>}
            {kind === 'scholarly' && <p>Use public terms only. Each query goes to the selected index without a saved key. Check <code>coverage</code> in the response for timeouts, quota limits and availability. Verify leads against the original sources.</p>}
            {kind === 'openapi' && <p>From the <a href={catalog.openapi_source}>APIs.guru directory</a>. Check the provider’s current terms and version before using a specification.</p>}
            {kind === 'community' && (
              <p>Check current terms, pricing and privacy before use. Offers are reported by the source.
                {' '}{catalog.attribution} · <a href={catalog.source}>Source revision</a> · <a href={catalog.license}>CC BY 4.0</a>
              </p>
            )}
            <ul>
              {rows.slice(0, limit).map(item => (
                <li key={item.id}>
                  <strong>{item.name}</strong>
                  <div>
                    {item.description}
                    {item.offer && <div>Reported offer · {item.offer}</div>}
                    {item.warnings?.map(flag => <strong key={flag}> · {flag.replace(/-/g, ' ')}</strong>)}
                    {kind === 'oauth' && <code>integration-hub google candidate-list</code>}
                    {kind === 'scholarly' && <code>web-search scholarly {item.scholarly} "cycle double cover" --provider {item.id} --limit 5 --json</code>}
                    {(kind === 'hub' || kind === 'oauth') && <code>integration-hub status --connections-only --connector {item.id}</code>}
                    {kind === 'hub' && <code>integration-hub create --connector {item.id} --id ID --credential-stdin</code>}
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
                    {kind === 'hub' && item.provider_check && <>
                      <code>integration-hub verify --connector {item.id} --id ID</code>
                      <small>{item.provider_check}</small>
                    </>}
                    {kind === 'mcp' && item.tools?.length > 0 && <ToolMatches item={item} />}
                    {kind === 'mcp' && <>
                      <code>integration-hub status --mcp-only --connector {item.id}</code>
                      <code>vrooli mcp show {item.id}</code>
                    </>}
                  </div>
                  {item.url?.startsWith('https://') && <a href={item.url} rel="noreferrer">{kind === 'openapi' ? 'View specification' : 'Visit ' + item.name} ↗</a>}
                </li>
              ))}
            </ul>
            {rows.length > limit && <Button variant="secondary" onClick={() => setShown({ ...shown, [kind]: limit + 30 })}>
              Show more ({rows.length - limit} remaining)
            </Button>}
          </details>
        );
      })}
    </section>
  );
}

function ToolMatches({ item }) {
  const matches = item.tool_matches?.filter(tool => item.tools.includes(tool.name)) || [];
  const tools = matches.length ? matches.map(tool => tool.name) : item.tools;
  return <>
    {matches.map(tool => (
      <div key={tool.name} className="matched-tool">
        <strong dir="ltr">{tool.name}</strong>
        <div>{tool.purpose}</div>
        {item.public_mcp && <code>integration-hub status --connector {item.id} --tool {tool.name}</code>}
      </div>
    ))}
    {item.public_mcp ? (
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
