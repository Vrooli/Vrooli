import type { DownloadApp } from '../../../shared/api/types';
export const titles = { privacy: 'Privacy', terms: 'Terms', help: 'Help', leaving: 'Leaving' };
const fields = {
  privacy: { collect: 'Information the app collects', sharing: 'Who receives it', ai: 'Use of AI', deletion: 'Deleting your account' },
  terms: { age: 'Who can use the app', conditions: 'Terms of use' },
  help: { support: 'Getting help' },
  leaving: { deletion: 'Deleting your account', support: 'Getting help' },
};
export type Page = keyof typeof titles;

// Only the active public bundle can supply a document. A draft or a similarly
// named app in another bundle is never a fallback for missing approved copy.
export function pageFor(downloads: DownloadApp[], bundle: string | undefined, slug: string | undefined, kind: Page) {
  if (!bundle || !slug) return;
  const app = downloads.find(item => item.app_key === slug && item.bundle_key === bundle);
  const pages = app?.metadata?.listing_pages;
  if (!app || !pages || typeof pages !== 'object' || !('app' in pages) || pages.app !== slug
    || !('revision' in pages) || typeof pages.revision !== 'number' || !Number.isSafeInteger(pages.revision) || pages.revision < 1) return;
  const copy = new Map(Object.entries(pages));
  const sections = [];
  for (const [key, heading] of Object.entries(fields[kind])) {
    const value: unknown = copy.get(key);
    if (typeof value !== 'string' || !value.trim()) return;
    sections.push({ heading, value });
  }
  return { title: `${app.name} · ${titles[kind]}`, sections };
}

