import React from 'react';
import { Button } from '@vrooli/react-component-library/Button/2';

const warnings = {
  any: 'Any warning',
  'logs-prompts': 'Logs prompts',
  'models-unconfirmed': 'Models unconfirmed',
  'base-url-unconfirmed': 'Base URL unconfirmed',
  'amount-unpublished': 'Amount unpublished',
  'terms-unpublished': 'Terms unpublished',
  'limited-time': 'Limited time',
  'not-chat': 'No chat',
};

export default function CommunityFilters({ filters, setFilters }) {
  const update = (key, value) => setFilters(previous => ({ ...previous, [key]: value }));
  return <fieldset className="integration-filter community-filters">
    <legend>Reported by Awesome Free AI APIs</legend>
    <label>Offer
      <select value={filters.offer || ''} onChange={event => update('offer', event.target.value)}>
        <option value="">All offers</option>
        <option value="permanent">Permanent</option>
        <option value="renewable">Renewable</option>
        <option value="trial">Trial</option>
      </select>
    </label>
    <label>Warning
      <select value={filters.warning || ''} onChange={event => update('warning', event.target.value)}>
        <option value="">All listings</option>
        {Object.entries(warnings).map(([id, text]) => <option key={id} value={id}>{text}</option>)}
      </select>
    </label>
    {[
      ['card', 'no', 'No card required'],
      ['phone', 'no', 'No phone required'],
      ['compatible', 'openai', 'OpenAI-compatible'],
    ].map(([key, value, title]) => (
      <label key={key}>
        <input type="checkbox" checked={filters[key] === value}
          onChange={event => update(key, event.target.checked ? value : '')} />
        {title}
      </label>
    ))}
    <Button variant="outline" onClick={() => setFilters({})}>Clear offer filters</Button>
    <small>Missing warnings don’t guarantee privacy. Check the provider’s current terms before sending data.</small>
  </fieldset>;
}

export function communityQuery(filters) {
  return Object.entries(filters).filter(([, value]) => value).map(([key, value]) => key + ':' + value).join(' ');
}
