import { cleanup, screen } from '@testing-library/react';
import { renderWithProviders as render } from '@vrooli/api-base/testing';
import { afterEach, expect, it } from 'vitest';
import { decodeProductPresentation } from '../presentation/decode';
import { publicConfig } from '../presentation/publicTestFixtures';
import type { LiveBlock } from './nightModel';
import { NightPage } from './NightPage';

const original = window.location.href;
const base = document.createElement('base');
afterEach(() => {
  cleanup();
  base.remove();
  window.history.replaceState(null, '', original);
});

function demo(id: string, renderer: string, heading: string): LiveBlock {
  return { id, kind: 'product-demo', version: 1, variant: 'live',
    content: { renderer_ref: renderer, heading, description: '', alt_text: heading } };
}

it.each([
  ['Start with Claude', 'web'],
  ['Its files', 'files'],
  ['Skip content', 'main'],
])('keeps “%s” on the current product page when assets use a root base', (label, target) => {
  const path = '/preview/apps/aquila?utm_source=guide&lang=en';
  window.history.replaceState(null, '', path + '#previous');
  base.href = '/';
  document.head.prepend(base);
  const presentation = decodeProductPresentation(publicConfig('/apps/aquila').presentation);
  presentation.app_key = 'web-console';
  presentation.spotlights = [{ app_key: 'web-console', slug: 'aquila', name: 'Aquila', detail_route: '/apps/aquila', tagline: '', description: '' }];
  presentation.page.theme.variant = 'night';
  presentation.page.blocks = [demo('start', 'aquila-launcher', 'Pick an agent'), demo('web', 'aquila-browser', 'Browser'), demo('files', 'aquila-files', 'Its files')];
  render(<NightPage presentation={presentation} />);

  const id = target === 'main' ? screen.getByRole('main').id : target;
  expect(document.getElementById(id)).toBeInTheDocument();
  expect(screen.getByRole('link', { name: label })).toHaveProperty('href', window.location.origin + path + '#' + id);
});
