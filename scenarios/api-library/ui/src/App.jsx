import React, { useState, useEffect } from 'react';
import APIDetailsDialog from './components/APIDetailsDialog.jsx';
import SearchResults from './components/SearchResults.jsx';
import { Search, Database, DollarSign, CheckCircle, Settings, Globe, Key, Calendar } from 'lucide-react';
import axios from 'axios';
import './App.css';
import './styles/brand.css';
import './design-tokens.css';
import DirectorySources from './DirectorySources.jsx';
import CommunityFilters, { communityQuery } from './CommunityFilters.jsx';
import Integrations from './Integrations.jsx';
import RegistrySearch from './RegistrySearch.jsx';
import RepositorySearch from './RepositorySearch.jsx';
import ModelRates from './ModelRates.jsx';
import { resolveApiBase, buildApiUrl as composeApiUrl } from '@vrooli/api-base';
import { AppShell as LibraryAppShell } from '@vrooli/react-component-library/AppShell/2';
import { BaseStyles } from '@vrooli/react-component-library/BaseStyles/1';
import { Button } from '@vrooli/react-component-library/Button/2';

const DEFAULT_API_PORT = import.meta.env.REACT_APP_API_PORT || '15100';

const API_BASE_URL = resolveApiBase({
  explicitUrl: import.meta.env.REACT_APP_API_URL,
  defaultPort: DEFAULT_API_PORT,
  appendSuffix: true,
});

const buildApiUrl = (path) => composeApiUrl(path, { baseUrl: API_BASE_URL });

const normalizeApiSummary = (api) => {
  const score = typeof api?.relevance_score === 'number' ? api.relevance_score : 1;
  const minPrice = typeof api?.min_price === 'number' ? api.min_price : null;
  const summary = (() => {
    if (typeof api?.pricing_summary === 'string' && api.pricing_summary.trim()) {
      return api.pricing_summary.trim();
    }
    if (minPrice === null || !Number.isFinite(minPrice) || minPrice < 0) {
      return 'Pricing not available';
    }
    const formatted = Number(minPrice).toLocaleString(undefined, {
      minimumFractionDigits: 0,
      maximumFractionDigits: 6,
    });
    return `$${formatted} per request · other fees may apply`;
  })();
  return {
    ...api,
    relevance_score: score,
    configured: Boolean(api?.configured),
    pricing_summary: summary,
    min_price: minPrice,
  };
};

function App() {
  const [directoryResults, setDirectoryResults] = useState(null);
  const [directoryQuery, setDirectoryQuery] = useState(() => new URLSearchParams(window.location.search).get('q') || '');
  const [directoryFilter, setDirectoryFilter] = useState('');
  const [communityFilters, setCommunityFilters] = useState({});
  const showCommunityFilters = directoryFilter === 'source:community';
  const [searchQuery, setSearchQuery] = useState('');
  const [searchResults, setSearchResults] = useState([]);
  const [selectedAPI, setSelectedAPI] = useState(null);
  const [configuredAPIs, setConfiguredAPIs] = useState([]);
  const [loading, setLoading] = useState(false);
  const [feedback, setFeedback] = useState('');
  const [activeTab, setActiveTab] = useState(() => {
    const tab = new URLSearchParams(window.location.search).get('tab');
    return ['search', 'integrations', 'rates', 'configured', 'research'].includes(tab) ? tab : 'search';
  });
  const [researchCapability, setResearchCapability] = useState('');
  const [hasSearched, setHasSearched] = useState(false);
  const [lastSearchTerm, setLastSearchTerm] = useState('');
  const [configuredOnly, setConfiguredOnly] = useState(false);
  const [maxPrice, setMaxPrice] = useState('');
  const [categoryInput, setCategoryInput] = useState('');
  const [searchMethod, setSearchMethod] = useState('keyword');
  const [isCompactView, setIsCompactView] = useState(() => {
    if (typeof window === 'undefined') {
      return false;
    }
    return window.innerWidth <= 768;
  });

  useEffect(() => {
    if (typeof window === 'undefined') {
      return undefined;
    }

    const updateCompactView = () => {
      setIsCompactView(window.innerWidth <= 768);
    };

    updateCompactView();
    window.addEventListener('resize', updateCompactView);

    return () => {
      window.removeEventListener('resize', updateCompactView);
    };
  }, []);

  useEffect(() => {
    fetchConfiguredAPIs();
    fetchInitialAPIs();
  }, []);

  const fetchConfiguredAPIs = async () => {
    try {
      const response = await axios.get(buildApiUrl('/configured'));
      setConfiguredAPIs(Array.isArray(response.data) ? response.data : []);
    } catch (error) {
      console.error('Failed to fetch configured APIs:', error);
    }
  };

  const fetchInitialAPIs = async () => {
    try {
      setLoading(true);
      const response = await axios.get(buildApiUrl('/apis'));
      const apis = Array.isArray(response.data) ? response.data : [];
      setSearchResults(apis.map(normalizeApiSummary));
      setSearchMethod('keyword');
    } catch (error) {
      console.error('Failed to load API catalog:', error);
    } finally {
      setLoading(false);
    }
  };

  const handleSearch = async (e) => {
    e.preventDefault();
    const term = searchQuery.trim();
    if (!term) return;

    setLoading(true);
    setHasSearched(false);
    try {
      const filters = {};
      if (configuredOnly) {
        filters.configured = true;
      }

      if (maxPrice.trim()) {
        const parsedPrice = Number(maxPrice.trim());
        if (!Number.isFinite(parsedPrice) || parsedPrice < 0) {
          setFeedback('Please enter a valid max price (non-negative number).');
          setLoading(false);
          return;
        }
        filters.max_price = parsedPrice;
      }

      const categories = categoryInput
        .split(',')
        .map((c) => c.trim())
        .filter((c) => c.length > 0);
      if (categories.length > 0) {
        filters.categories = categories;
      }

      const payload = {
        query: term,
        limit: 20,
      };

      if (Object.keys(filters).length > 0) {
        payload.filters = filters;
      }

      setLastSearchTerm(term);
      setDirectoryResults(null);
      setSearchResults([]);
      const response = await axios.post(buildApiUrl('/search'), payload);
      setHasSearched(true);
      const results = Array.isArray(response.data?.results) ? response.data.results : [];
      setDirectoryResults(response.data?.integrations);
      setSearchResults(results.map(normalizeApiSummary));
      setFeedback('');
      setSearchMethod(response.data?.method === 'semantic' ? 'semantic' : 'keyword');
    } catch (error) {
      console.error('Search failed:', error);
      setFeedback('Search failed. Please try again.');
    } finally {
      setLoading(false);
    }
  };

  const fetchAPIDetails = async (apiId) => {
    setLoading(true);
    try {
      const response = await axios.get(buildApiUrl(`/apis/${apiId}`));
      if (!response.data?.api) throw new Error('Missing API details');
      setSelectedAPI(response.data);
    } catch (error) {
      console.error('Failed to fetch API details:', error);
      setFeedback('Failed to fetch API details');
    } finally {
      setLoading(false);
    }
  };

  const closeDetails = () => {
    setSelectedAPI(null);
  };

  const handleRequestResearch = async (e) => {
    e.preventDefault();
    if (!researchCapability.trim()) return;

    setLoading(true);
    try {
      const response = await axios.post(buildApiUrl('/request-research'), {
        capability: researchCapability
      });
      setFeedback(`Research requested! ID: ${response.data.research_id}. Estimated time: ${response.data.estimated_time} seconds.`);
      setResearchCapability('');
    } catch (error) {
      console.error('Failed to request research:', error);
      setFeedback('Failed to request research');
    } finally {
      setLoading(false);
    }
  };

  const shellItems = [
    { id: 'search', label: 'Search APIs', href: '#search', icon: <Search size={16} />, current: activeTab === 'search' },
    { id: 'integrations', label: 'Integrations', href: '#integrations', icon: <Globe size={16} />, current: activeTab === 'integrations' },
    { id: 'rates', label: 'Model rates', href: '#rates', icon: <DollarSign size={16} />, current: activeTab === 'rates' },
    { id: 'configured', label: `Configured (${configuredAPIs.length})`, href: '#configured', icon: <Key size={16} />, current: activeTab === 'configured' },
    { id: 'research', label: 'Request Research', href: '#research', icon: <Globe size={16} />, current: activeTab === 'research' },
  ];

  return (
    <>
      <BaseStyles />
    <LibraryAppShell
      brand="API Library"
      brandMark={<Database aria-hidden="true" />}
      items={shellItems}
      density="sidebar"
      mobileNav="tabs"
      mainMode="scroll"
      header={<span className="header-subtitle">API discovery and connections</span>}
      utility={<span className="text-sm">{configuredAPIs.length} configured</span>}
      onNavigate={(item) => setActiveTab(item.id)}
      testId="api-library-shell"
      mainClassName="main-content"
    >
      <>
        <h1 className="page-heading">API Library</h1>
        {feedback && <p role="status" aria-live="polite">{feedback}</p>}
        {activeTab === 'rates' && <ModelRates endpoint={buildApiUrl('/model-rates')} />}
        {activeTab === 'integrations' && (
          <div className="search-section">
            <h2>Integrations</h2>
            <div className="search-input-wrapper">
              <Search className="search-icon" aria-hidden="true" />
              <input className="search-input" type="search" aria-label="Find integrations"
              placeholder={directoryFilter === 'tool:*' ? 'Try Markdown, GitHub question or list regions' : 'Search providers, tools or capabilities'} value={directoryQuery}
              onChange={event => setDirectoryQuery(event.target.value)} />
            </div>
            <label className="integration-filter">Show
              <select value={directoryFilter} onChange={event => { setDirectoryFilter(event.target.value); setCommunityFilters({}); }}>
                <option value="">All integrations</option>
                <option value="trust:built-in">Built-in only</option>
                <option value="source:hub">Managed API keys</option>
                <option value="source:oauth">OAuth accounts</option>
                <option value="source:mcp">Built-in MCP servers</option>
                <option value="access:public">Public MCP tools</option>
                <option value="access:oauth">OAuth connections</option>
                <option value="access:key">API key connectors</option>
                <option value="access:host">Host-managed MCP servers</option>
                <option value="tool:*">MCP tools by task</option>
                <option value="source:scholarly">Scholarly indexes</option>
                <option value="trust:unreviewed">Unreviewed listings</option>
                <option value="source:community">Awesome Free AI APIs</option>
                <option value="source:openapi">APIs.guru</option>
                <option value="source:public-apis">Public APIs repository</option>
                <option value="source:awesome-mcp">Awesome MCP Servers</option>
              </select>
            </label>
            {!directoryFilter && directoryQuery.trim() && <>
              <RegistrySearch key={directoryQuery.trim()} term={directoryQuery.trim()} endpoint={buildApiUrl('/integrations/registry')} />
              <RepositorySearch key={`repositories:${directoryQuery.trim()}`} term={directoryQuery.trim()} endpoint={buildApiUrl('/integrations/repositories')} />
            </>}
            {showCommunityFilters && <CommunityFilters filters={communityFilters} setFilters={setCommunityFilters} />}
            <DirectorySources endpoint={buildApiUrl('/integration-sources')} />
            <Integrations onProvider={id => { setDirectoryFilter(''); setCommunityFilters({}); setDirectoryQuery('provider:' + id); }} onRates={() => setActiveTab('rates')} endpoint={buildApiUrl('/integrations')} term={[directoryFilter, showCommunityFilters && communityQuery(communityFilters), directoryQuery.trim()].filter(Boolean).join(' ')} />
          </div>
        )}
        {activeTab === 'search' && (
          <div className="search-section">
            <form onSubmit={handleSearch} className="search-form">
              <div className="search-input-wrapper">
                <Search className="search-icon" />
                <input
                  type="text"
                  placeholder="Search for APIs by capability (e.g., 'send emails', 'process payments')"
                  value={searchQuery}
                  onChange={(e) => setSearchQuery(e.target.value)}
                  className="search-input"
                />
                <Button type="submit" className="search-button" variant="primary" disabled={loading}>
                  {loading ? 'Searching...' : 'Search'}
                </Button>
              </div>
            </form>

            <div className="search-filters">
              <label className="filter-checkbox">
                <input
                  type="checkbox"
                  checked={configuredOnly}
                  onChange={(e) => setConfiguredOnly(e.target.checked)}
                />
                Show configured APIs only
              </label>

              <div className="filter-field">
                <label htmlFor="max-price-input">Max price per request</label>
                <input
                  id="max-price-input"
                  type="number"
                  min="0"
                  step="0.000001"
                  value={maxPrice}
                  onChange={(e) => setMaxPrice(e.target.value)}
                  placeholder="e.g. 0.01"
                />
              </div>

              <div className="filter-field">
                <label htmlFor="category-input">Categories</label>
                <input
                  id="category-input"
                  type="text"
                  value={categoryInput}
                  onChange={(e) => setCategoryInput(e.target.value)}
                  placeholder="Comma separated (e.g. email, sms)"
                />
              </div>
            </div>

            <SearchResults
              directoryResults={directoryResults}
              searchResults={searchResults}
              searchMethod={searchMethod}
              isCompactView={isCompactView}
              lastSearchTerm={lastSearchTerm}
              hasSearched={hasSearched}
              loading={loading}
              onSelectAPI={fetchAPIDetails}
              onShowAllIntegrations={(term) => {
                setDirectoryQuery(term);
                setDirectoryFilter('');
                setActiveTab('integrations');
              }}
              onRates={() => setActiveTab('rates')}
            />
          </div>
        )}

        {activeTab === 'configured' && (
          <div className="configured-section">
            <h2>Configured APIs</h2>
            <p>These are local configuration records. For saved keys, provider checks and MCP status, run <code>integration-hub status</code>.</p>
            <div className="configured-grid">
              {configuredAPIs.map((api) => (
                <div key={api.id} className="configured-card">
                  <div className="configured-header">
                    <h3>{api.name}</h3>
                    <CheckCircle className="configured-icon-large" />
                  </div>
                  <p className="api-provider">{api.provider}</p>
                  <p className="api-description">{api.description}</p>
                  <div className="configured-meta">
                    <span>
                      <Settings size={14} />
                      {api.environment}
                    </span>
                    <span>
                      <Calendar size={14} />
                      {api.configuration_date ? new Date(api.configuration_date).toLocaleDateString() : "Date unknown"}
                    </span>
                  </div>
                </div>
              ))}
              {configuredAPIs.length === 0 && (
                <p className="empty-state">No APIs configured yet</p>
              )}
            </div>
          </div>
        )}

        {activeTab === 'research' && (
          <div className="research-section">
            <h2>Request API Research</h2>
            <p className="research-description">
              Can't find the API you need? Request automated research to discover new APIs.
            </p>
            <form onSubmit={handleRequestResearch} className="research-form">
              <textarea
                placeholder="Describe the capability you need (e.g., 'payment processing for European markets with strong PSD2 compliance')"
                value={researchCapability}
                onChange={(e) => setResearchCapability(e.target.value)}
                className="research-input"
                rows={4}
              />
              <Button type="submit" className="research-button" variant="primary" disabled={loading}>
                <Globe size={16} />
                {loading ? 'Requesting...' : 'Request Research'}
              </Button>
            </form>
          </div>
        )}
      </>

      {selectedAPI && (
        <APIDetailsDialog selectedAPI={selectedAPI} onClose={closeDetails}
          onRefresh={() => fetchAPIDetails(selectedAPI.api.id)} onFeedback={setFeedback}
          apiBaseUrl={API_BASE_URL} />
      )}
    </LibraryAppShell>
  </>
);
}

export default App;
