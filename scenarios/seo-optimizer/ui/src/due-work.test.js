import { readFileSync } from 'node:fs';
import { expect, test, vi } from 'vitest';
import { loadDueWorkDetail, renderDueWorkRecord, selectDueWorkItem } from './app/due-work.js';

const page = new DOMParser().parseFromString(
    readFileSync(`${process.cwd()}/src/app/due-work.html`, 'utf8'),
    'text/html'
);

function fixture() {
    document.body.replaceChildren(...Array.from(page.body.childNodes, node => node.cloneNode(true)));
    return document;
}

function snapshot(overrides = {}) {
    return {
        schema_version: 1,
        contract: 'seo.due-work',
        source_id: 'seo-optimizer',
        snapshot_revision: 1,
        observed_at: '2026-12-08T18:00:00Z',
        completeness: 'complete',
        freshness: 'stale',
        items: [{
            id: 'seo-canonical-live',
            revision: 1,
            status: 'proposed',
            semantic_type: 'verification',
            summary: 'Verify the canonical origin after its approved change',
            due_at: '2026-12-09',
            due_meaning: 'wanted_by',
            timezone: 'America/New_York',
            date_precision: 'date',
            updated_at: '2026-12-08T18:00:00Z',
            owner_route: '/api/v1/due-work',
            source_revision: 'private-source-ref',
            evidence_uri: 'private/SP6/audit.md',
            audit_payload: { body: 'private audit data' }
        }],
        ...overrides
    };
}

test('selects the stable owner item and retains only the approved UI fields', () => {
    const selected = selectDueWorkItem(snapshot(), 'seo-canonical-live', 1);

    expect(selected.snapshot).toEqual({
        contract: 'seo.due-work',
        source_id: 'seo-optimizer',
        snapshot_revision: 1,
        observed_at: '2026-12-08T18:00:00Z',
        completeness: 'complete',
        freshness: 'stale'
    });
    expect(selected.item).toEqual({
        id: 'seo-canonical-live',
        revision: 1,
        status: 'proposed',
        semantic_type: 'verification',
        summary: 'Verify the canonical origin after its approved change',
        due_at: '2026-12-09',
        due_meaning: 'wanted_by',
        timezone: 'America/New_York',
        date_precision: 'date',
        updated_at: '2026-12-08T18:00:00Z'
    });
    expect(JSON.stringify(selected)).not.toContain('private');
});

test('requires the current snapshot revision and a matching stable item ID', () => {
    expect(() => selectDueWorkItem(snapshot({ snapshot_revision: 2 }), 'seo-canonical-live', 1)).toThrow(/no longer current/);
    expect(() => selectDueWorkItem(snapshot(), 'missing-item', 1)).toThrow(/No SEO owner work item/);
});

test('renders owner text literally and keeps lifecycle and due-date meaning visible', () => {
    const document = fixture();
    const selected = selectDueWorkItem(snapshot({ items: [{
        ...snapshot().items[0], summary: '<img src=x onerror=alert(1)>', status: 'verified'
    }] }), 'seo-canonical-live', 1);
    renderDueWorkRecord(document, selected);

    expect(document.getElementById('item-summary').textContent).toBe('<img src=x onerror=alert(1)>');
    expect(document.getElementById('item-summary').querySelector('img')).toBeNull();
    expect(document.getElementById('item-status').textContent).toBe('verified');
    expect(document.getElementById('due-meaning').textContent).toBe('wanted_by');
    expect(document.getElementById('due-value').textContent).toBe('2026-12-09 (America/New_York calendar date)');
});

test('detail loader uses the protected snapshot API and reports authorization failure', async () => {
    const document = fixture();
    const fetchImpl = vi.fn().mockResolvedValue({ ok: false, status: 403 });

    await loadDueWorkDetail({
        document,
        location: { pathname: '/work/seo-canonical-live', search: '?snapshot_revision=1' },
        fetchImpl
    });

    expect(fetchImpl).toHaveBeenCalledWith(expect.stringMatching(/\/api\/v1\/due-work$/), { cache: 'no-store' });
    expect(document.getElementById('detail-status').textContent).toContain('approved seo-optimizer:read service authority');
    expect(document.getElementById('detail-record').hidden).toBe(true);
});

test('detail loader fails closed when its snapshot revision has advanced', async () => {
    const document = fixture();
    const fetchImpl = vi.fn().mockResolvedValue({ ok: true, json: async () => snapshot({ snapshot_revision: 2 }) });

    await loadDueWorkDetail({
        document,
        location: { pathname: '/work/seo-canonical-live', search: '?snapshot_revision=1' },
        fetchImpl
    });

    expect(document.getElementById('detail-status').textContent).toContain('no longer current');
    expect(document.getElementById('detail-record').hidden).toBe(true);
});
