import React from 'react';
import { CheckCircle, DollarSign, Globe, Key, Sparkles, Tag } from 'lucide-react';
import { Button } from '@vrooli/react-component-library/Button/2';
import { IntegrationResults } from '../Integrations.jsx';

function getAvatarInitials(name = '') {
  if (!name || typeof name !== 'string' || !name.trim()) return 'API';
  const trimmed = name.trim();
  const words = trimmed.split(/\s+/).filter(Boolean);
  if (words.length === 1) {
    const cleaned = words[0].replace(/[^a-zA-Z0-9]/g, '');
    return (cleaned.slice(0, 2) || words[0].slice(0, 2)).toUpperCase();
  }
  return `${words[0][0] || ''}${words[1][0] || ''}`.toUpperCase() || trimmed.slice(0, 2).toUpperCase();
}

function getHostname(url) {
  if (!url || typeof url !== 'string') return null;
  try { return new URL(url).hostname.replace(/^www\./i, ''); }
  catch { const host = url.replace(/^https?:\/\//i, '').replace(/\/.*$/, ''); return host || null; }
}

function normalizeStatusClass(status) {
  if (!status || typeof status !== 'string') return 'status-default';
  return `status-${status.toLowerCase().replace(/[^a-z0-9]+/g, '-')}`;
}

export default function SearchResults({ directoryResults, searchResults, searchMethod, isCompactView,
  lastSearchTerm, hasSearched, loading, onSelectAPI, onShowAllIntegrations, onRates }) {
  return (
    <>
            {directoryResults?.results?.length > 0 && (
              <>
                {directoryResults.total > directoryResults.results.length && (
                  <div className="integration-preview">
                    <span>Showing {directoryResults.results.length} of {directoryResults.total} integration matches</span>
                    <Button variant="secondary" type="button" onClick={() => {
                      onShowAllIntegrations(lastSearchTerm);
                    }}>View all integration matches</Button>
                  </div>
                )}
                <IntegrationResults onRates={onRates} catalog={directoryResults} term={lastSearchTerm} />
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
                          onClick={() => onSelectAPI(api.id)}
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
                        onClick={() => onSelectAPI(api.id)}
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
    </>
  );
}
