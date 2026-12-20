import React from 'react';
import { act } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { expectNoA11yViolations } from '@vrooli/api-base/testing';
import { renderWithProviders } from './test-utils/renderWithProviders';
import App from './App.jsx';

vi.mock('axios', () => ({
  default: { get: vi.fn().mockResolvedValue({ data: [] }), post: vi.fn().mockResolvedValue({ data: { results: [] } }) },
}));

vi.mock('@vrooli/react-component-library/BaseStyles/1', () => ({
  BaseStyles: () => null,
}));

describe('API Library accessibility', () => {
  it('renders the initial catalog shell without axe violations', async () => {
    let rendered;
    await act(async () => { rendered = renderWithProviders(<App />); });
    expect(rendered.container.querySelector('#api-library-shell-main')).toBeTruthy();
    await expectNoA11yViolations(rendered.container);
  });
});
