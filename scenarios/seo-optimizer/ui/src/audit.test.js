import { expect, test, vi } from 'vitest';
import { mountScenario } from './test-utils/mountScenario.js';

test('audits exactly one URL and shows a detected crawler directive as text', async () => {
    const { fetch, element } = await mountScenario({
        status: 'success',
        score: 60,
        score_basis: 'Rule-based local audit',
        technical_audit: {
            status_code: 200,
            response_transfer_ms: 13,
            missing: ['core_web_vitals']
        },
        content_audit: { word_count: 80 },
        performance_audit: { status: 'partial', missing: ['mobile_score'] },
        issues: [{
            code: 'noindex_declared',
            type: 'indexability',
            severity: 'high',
            description: 'Observed noindex on <preview>'
        }]
    });

    const url = 'https://preview.example.test/';
    element('audit-url').value = url;
    element('start-audit').click();

    await vi.waitFor(() => expect(element('issues-list').textContent).toContain('Observed noindex on <preview>'));
    expect(fetch).toHaveBeenCalledOnce();
    expect(fetch.mock.calls[0][0]).toMatch(/\/api\/seo-audit$/);
    expect(JSON.parse(fetch.mock.calls[0][1].body)).toEqual({ url });
    expect(element('audit-score-basis').textContent).toBe('Rule-based local audit');
    expect(element('issues-list').querySelector('preview')).toBeNull();
    expect(element('issues-list').textContent).toContain('mobile score is unavailable');
    expect(document.querySelector('.score-value').textContent).toBe('60');
    expect(element('loading').classList.contains('active')).toBe(false);
});

test('preserves an unavailable audit reason and leaves its score empty', async () => {
    const { element } = await mountScenario({
        status: 'error',
        score_basis: 'Unavailable because the target could not be audited',
        issues: [{ code: 'fetch_failed', type: 'connectivity', severity: 'critical', description: 'Failed to fetch URL' }]
    });
    element('audit-url').value = 'https://unavailable.example.test/';
    element('start-audit').click();

    await vi.waitFor(() => expect(element('issues-list').textContent).toContain('Failed to fetch URL'));
    expect(document.querySelector('.score-value').textContent).toBe('—');
    expect(element('audit-score-basis').textContent).toContain('could not be audited');
    expect(element('loading').classList.contains('active')).toBe(false);
});

test('missing URL asks for input without calling the API', async () => {
    const { fetch, element } = await mountScenario({});
    element('start-audit').click();

    expect(alert).toHaveBeenCalledWith('Please enter a URL to audit');
    expect(fetch).not.toHaveBeenCalled();
});
