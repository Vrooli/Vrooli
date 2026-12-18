import { readFileSync } from 'node:fs';
import { vi } from 'vitest';

const html = readFileSync(process.cwd() + '/index.html', 'utf8');
const body = new DOMParser().parseFromString(html, 'text/html').body;

export async function mountScenario(response) {
    document.body.replaceChildren(...Array.from(body.childNodes, node => node.cloneNode(true)));
    const fetch = vi.fn().mockResolvedValue({
        ok: true,
        json: async () => response
    });
    vi.stubGlobal('fetch', fetch);
    vi.stubGlobal('alert', vi.fn());
    vi.resetModules();
    await import('../../script.js');
    return { fetch, element: id => document.getElementById(id) };
}
