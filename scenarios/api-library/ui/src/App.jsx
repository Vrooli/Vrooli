import React, { useState, useEffect } from 'react';
import { Search, Database, Tag, DollarSign, AlertCircle, CheckCircle, XCircle, Plus, BookOpen, Settings, Globe, Key, Calendar, FileText, Sparkles } from 'lucide-react';
import axios from 'axios';
import './App.css';
import DirectorySources from './DirectorySources.jsx';
import CommunityFilters, { communityQuery } from './CommunityFilters.jsx';
import Integrations, { IntegrationResults } from './Integrations.jsx';
import RegistrySearch from './RegistrySearch.jsx';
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

function webLink(value) {
  try {
    const url = new URL(value);
    return ['http:', 'https:'].includes(url.protocol) && !url.username && !url.password;
  } catch {
    return false;
  }
}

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
  const [directoryQuery, setDirectoryQuery] = useState('');
  const [directoryFilter, setDirectoryFilter] = useState('');
  const [communityFilters, setCommunityFilters] = useState({});
  const showCommunityFilters = directoryFilter === 'source:community';
  const [searchQuery, setSearchQuery] = useState('');
  const [searchResults, setSearchResults] = useState([]);
  const [selectedAPI, setSelectedAPI] = useState(null);
  const [configuredAPIs, setConfiguredAPIs] = useState([]);
  const [loading, setLoading] = useState(false);
  const [feedback, setFeedback] = useState('');
  const [activeTab, setActiveTab] = useState('search');
  const [showAddNote, setShowAddNote] = useState(false);
  const [newNote, setNewNote] = useState({ content: '', type: 'tip' });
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
    setShowAddNote(false);
    setNewNote({ content: '', type: 'tip' });
  };

  const handleAddNote = async () => {
    if (!selectedAPI || !newNote.content.trim()) return;

    try {
      await axios.post(buildApiUrl(`/apis/${selectedAPI.api.id}/notes`), {
        content: newNote.content,
        type: newNote.type
      });
      
      // Refresh API details to show new note
      await fetchAPIDetails(selectedAPI.api.id);
      setNewNote({ content: '', type: 'tip' });
      setShowAddNote(false);
      setFeedback('Note added successfully!');
    } catch (error) {
      console.error('Failed to add note:', error);
      setFeedback('Failed to add note');
    }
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

  const getNoteIcon = (type) => {
    switch (type) {
      case 'gotcha':
      case 'warning':
        return <AlertCircle className="note-icon warning" />;
      case 'success':
        return <CheckCircle className="note-icon success" />;
      case 'failure':
        return <XCircle className="note-icon failure" />;
      default:
        return <FileText className="note-icon info" />;
    }
  };

  const getStatusBadge = (status) => {
    const statusClasses = {
      active: 'badge-success',
      deprecated: 'badge-warning',
      sunset: 'badge-error',
      beta: 'badge-info'
    };
    return <span className={`badge ${statusClasses[status] || 'badge-default'}`}>{status}</span>;
  };

  const getAvatarInitials = (name = '') => {
    if (!name || typeof name !== 'string') {
      return 'API';
    }

    const trimmed = name.trim();
    if (!trimmed) {
      return 'API';
    }

    const words = trimmed.split(/\s+/).filter(Boolean);
    if (words.length === 1) {
      const cleaned = words[0].replace(/[^a-zA-Z0-9]/g, '');
      return (cleaned.slice(0, 2) || words[0].slice(0, 2)).toUpperCase();
    }

    const first = words[0][0] || '';
    const second = words[1][0] || '';
    const initials = `${first}${second}`.trim();
    return (initials || trimmed.slice(0, 2)).toUpperCase();
  };

  const getHostname = (url) => {
    if (!url || typeof url !== 'string') {
      return null;
    }

    try {
      const hostname = new URL(url).hostname;
      return hostname.replace(/^www\./i, '');
    } catch (err) {
      const sanitized = url.replace(/^https?:\/\//i, '').replace(/\/.*$/, '');
      return sanitized ? sanitized : null;
    }
  };

  const normalizeStatusClass = (status) => {
    if (!status || typeof status !== 'string') {
      return 'status-default';
    }

    return `status-${status.toLowerCase().replace(/[^a-z0-9]+/g, '-')}`;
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
                <option value="tool:*">MCP tools by task</option>
                <option value="source:scholarly">Scholarly indexes</option>
                <option value="trust:unreviewed">Unreviewed listings</option>
                <option value="source:community">Awesome Free AI APIs</option>
                <option value="source:openapi">APIs.guru</option>
              </select>
            </label>
            {!directoryFilter && directoryQuery.trim() && <RegistrySearch key={directoryQuery.trim()} term={directoryQuery.trim()} />}
            {showCommunityFilters && <CommunityFilters filters={communityFilters} setFilters={setCommunityFilters} />}
            <DirectorySources endpoint={buildApiUrl('/integration-sources')} />
            <Integrations onRates={() => setActiveTab('rates')} endpoint={buildApiUrl('/integrations')} term={[directoryFilter, showCommunityFilters && communityQuery(communityFilters), directoryQuery.trim()].filter(Boolean).join(' ')} />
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

            {directoryResults?.results?.length > 0 && (
              <>
                {directoryResults.total > directoryResults.results.length && (
                  <div className="integration-preview">
                    <span>Showing {directoryResults.results.length} of {directoryResults.total} integration matches</span>
                    <Button variant="secondary" type="button" onClick={() => {
                      setDirectoryQuery(lastSearchTerm);
                      setDirectoryFilter('');
                      setActiveTab('integrations');
                    }}>View all integration matches</Button>
                  </div>
                )}
                <IntegrationResults onRates={() => setActiveTab('rates')} catalog={directoryResults} term={lastSearchTerm} />
              </>
            )}
            {searchResults.length > 0 && (
              <>
                <div className="results-meta">
                  <span>{`${searchResults.length} ${searchResults.length === 1 ? 'result' : 'results'}`}</span>
                  <span className={`method-badge ${searchMethod}`}>
                    {searchMethod === 'semantic' ? 'Semantic match' : 'Keyword match'}
                  </span>
                </div>
                {isCompactView ? (
                  <ul className="results-list">
                    {searchResults.map((api) => (
                      <li key={api.id} className="results-list-item">
                        <button
                          type="button"
                          className="api-list-item"
                          onClick={() => fetchAPIDetails(api.id)}
                        >
                          <div className="api-list-primary">
                            <div className="api-avatar" aria-hidden="true">
                              {getAvatarInitials(api.name || api.provider)}
                            </div>
                            <div className="api-list-titles">
                              <h3>{api.name}</h3>
                              <div className="api-list-subtitle">
                                <span>{api.provider}</span>
                                {getHostname(api.base_url) && (
                                  <>
                                    <span className="list-separator" aria-hidden="true">•</span>
                                    <span>{getHostname(api.base_url)}</span>
                                  </>
                                )}
                              </div>
                            </div>
                            <div className="api-list-flags">
                              {api.status && (
                                <span className={`api-status-chip compact ${normalizeStatusClass(api.status)}`}>
                                  <span className="status-dot" aria-hidden="true" />
                                  <span className="status-label">{api.status}</span>
                                </span>
                              )}
                              {api.configured && (
                                <span className="configured-pill compact">
                                  <CheckCircle size={12} />
                                  Configured
                                </span>
                              )}
                            </div>
                          </div>
                          <div className="api-list-meta">
                            <span className="category-chip compact">
                              <Tag size={12} />
                              {api.category || 'uncategorized'}
                            </span>
                            <span className="api-list-meta-item">
                              <Key size={12} />
                              {api.auth_type || 'Auth TBD'}
                            </span>
                            <span className="api-list-meta-item">
                              <DollarSign size={12} />
                              {api.pricing_summary || 'Pricing not available'}
                            </span>
                            <span className="api-list-meta-item match">
                              <Sparkles size={12} />
                              {`Match ${Math.round(api.relevance_score * 100)}%`}
                            </span>
                          </div>
                          <p className="api-list-description">{api.description}</p>
                        </button>
                      </li>
                    ))}
                  </ul>
                ) : (
                  <div className="results-grid">
                    {searchResults.map((api) => (
                      <div
                        key={api.id}
                        className="api-card"
                        onClick={() => fetchAPIDetails(api.id)}
                      >
                        <div className="api-card-topline">
                          <span className="category-chip">
                            <Tag size={12} />
                            {api.category || 'uncategorized'}
                          </span>
                          {api.configured && (
                            <span className="configured-pill">
                              <CheckCircle size={14} />
                              Configured
                            </span>
                          )}
                        </div>
                        <div className="api-card-header">
                          <div className="api-avatar" aria-hidden="true">
                            {getAvatarInitials(api.name || api.provider)}
                          </div>
                          <div className="api-card-title">
                            <h3>{api.name}</h3>
                            <p className="api-provider">{api.provider}</p>
                          </div>
                          {api.status && (
                            <div className={`api-status-chip ${normalizeStatusClass(api.status)}`}>
                              <span className="status-dot" aria-hidden="true" />
                              <span className="status-label">{api.status}</span>
                            </div>
                          )}
                        </div>
                        <div className="api-card-quick-meta">
                          <div className="quick-meta-item">
                            <Key size={14} />
                            <span>{api.auth_type || 'Auth TBD'}</span>
                          </div>
                          {getHostname(api.base_url) && (
                            <div className="quick-meta-item">
                              <Globe size={14} />
                              <span>{getHostname(api.base_url)}</span>
                            </div>
                          )}
                        </div>
                        <p className="api-description">{api.description}</p>
                        <div className="api-card-metrics">
                          <div className="api-metric">
                            <DollarSign size={14} />
                            <span>{api.pricing_summary || 'Pricing not available'}</span>
                          </div>
                          <div className="api-metric match">
                            <Sparkles size={14} />
                            <span>{`Match ${Math.round(api.relevance_score * 100)}%`}</span>
                          </div>
                        </div>
                        {Array.isArray(api.tags) && api.tags.length > 0 && (
                          <div className="api-card-tags">
                            {api.tags.slice(0, 3).map((tag, idx) => (
                              <span key={`${api.id}-tag-${idx}`} className="api-tag">{tag}</span>
                            ))}
                            {api.tags.length > 3 && (
                              <span className="api-tag more">+{api.tags.length - 3}</span>
                            )}
                          </div>
                        )}
                      </div>
                    ))}
                  </div>
                )}
              </>
            )}
            {hasSearched && !loading && !directoryResults?.results?.length && searchResults.length === 0 && (
              <div className="empty-state">
                {lastSearchTerm
                  ? `No APIs matched "${lastSearchTerm}". Try different keywords or broaden the capability.`
                  : 'No APIs matched your search.'}
              </div>
            )}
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
        <div className="modal-overlay" onClick={closeDetails}>
          <div className="modal" role="dialog" aria-modal="true" aria-label={selectedAPI.api.name} onClick={(e) => e.stopPropagation()}>
            <div className="modal-header">
              <h2>{selectedAPI.api.name}</h2>
              {getStatusBadge(selectedAPI.api.status)}
              <Button className="close-button" variant="ghost" size="icon" aria-label="Close API details" onClick={closeDetails}>×</Button>
            </div>
            
            <div className="modal-body">
              <div className="api-details">
                <div className="detail-row">
                  <span className="detail-label">Provider:</span>
                  <span>{selectedAPI.api.provider}</span>
                </div>
                <div className="detail-row">
                  <span className="detail-label">Category:</span>
                  <span>{selectedAPI.api.category || 'N/A'}</span>
                </div>
                <div className="detail-row">
                  <span className="detail-label">Auth Type:</span>
                  <span>{selectedAPI.api.auth_type || 'N/A'}</span>
                </div>
                <div className="detail-row">
                  <span className="detail-label">Description:</span>
                  <p>{selectedAPI.api.description}</p>
                </div>
                
                {webLink(selectedAPI.api.base_url) && (
                  <div className="detail-row">
                    <span className="detail-label">Base URL:</span>
                    <a href={selectedAPI.api.base_url} target="_blank" rel="noopener noreferrer">
                      {selectedAPI.api.base_url}
                    </a>
                  </div>
                )}
                
                {webLink(selectedAPI.api.documentation_url) && (
                  <div className="detail-row">
                    <span className="detail-label">Documentation:</span>
                    <a href={selectedAPI.api.documentation_url} target="_blank" rel="noopener noreferrer">
                      <BookOpen size={14} /> View Docs
                    </a>
                  </div>
                )}
                
                {webLink(selectedAPI.api.pricing_url) && (
                  <div className="detail-row">
                    <span className="detail-label">Pricing:</span>
                    <a href={selectedAPI.api.pricing_url} target="_blank" rel="noopener noreferrer">
                      <DollarSign size={14} /> View Pricing
                    </a>
                  </div>
                )}
                
                {selectedAPI.api.tags && selectedAPI.api.tags.length > 0 && (
                  <div className="detail-row">
                    <span className="detail-label">Tags:</span>
                    <div className="tags-list">
                      {selectedAPI.api.tags.map((tag, idx) => (
                        <span key={idx} className="tag">{tag}</span>
                      ))}
                    </div>
                  </div>
                )}
              </div>

              <div className="notes-section">
                <div className="notes-header">
                  <h3>Notes & Gotchas</h3>
                  <Button
                    className="add-note-button"
                    variant="primary"
                    onClick={() => setShowAddNote(!showAddNote)}
                  >
                    <Plus size={16} /> Add Note
                  </Button>
                </div>
                
                {showAddNote && (
                  <div className="add-note-form">
                    <select aria-label="Note type"
                      value={newNote.type}
                      onChange={(e) => setNewNote({...newNote, type: e.target.value})}
                      className="note-type-select"
                    >
                      <option value="tip">Tip</option>
                      <option value="gotcha">Gotcha</option>
                      <option value="warning">Warning</option>
                      <option value="example">Example</option>
                      <option value="success">Success Story</option>
                      <option value="failure">Failure/Issue</option>
                    </select>
                    <textarea
                      placeholder="Enter your note..."
                      value={newNote.content}
                      onChange={(e) => setNewNote({...newNote, content: e.target.value})}
                      className="note-input"
                      rows={3}
                    />
                    <div className="note-actions">
                      <Button onClick={handleAddNote} className="save-note-button" variant="primary">Save</Button>
                      <Button onClick={() => setShowAddNote(false)} className="cancel-note-button" variant="secondary">Cancel</Button>
                    </div>
                  </div>
                )}
                
                <div className="notes-list">
                  {selectedAPI.notes && selectedAPI.notes.length > 0 ? (
                    selectedAPI.notes.map((note) => (
                      <div key={note.id} className={`note note-${note.type}`}>
                        <div className="note-header">
                          {getNoteIcon(note.type)}
                          <span className="note-type">{note.type.toUpperCase()}</span>
                          <span className="note-date">
                            {new Date(note.created_at).toLocaleDateString()}
                          </span>
                        </div>
                        <p className="note-content">{note.content}</p>
                        <span className="note-author">by {note.created_by}</span>
                      </div>
                    ))
                  ) : (
                    <p className="no-notes">No notes yet. Be the first to add one!</p>
                  )}
                </div>
              </div>
            </div>
          </div>
        </div>
      )}
    </LibraryAppShell>
  </>
);
}

export default App;
