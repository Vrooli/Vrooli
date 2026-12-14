// Ensure iframe bridge initialization when embedded in orchestrator preview
(function initializeIframeBridge() {
    if (typeof window === 'undefined') {
        return;
    }
    if (window.__seoOptimizerBridgeInitialized) {
        return;
    }
    if (window.parent !== window && typeof window.initIframeBridgeChild === 'function') {
        window.initIframeBridgeChild({ appId: 'seo-optimizer-ui' });
        window.__seoOptimizerBridgeInitialized = true;
    }
})();

// SEO Optimizer Frontend JavaScript
const API_URL = `${window.location.protocol}//${window.location.host}`;
// View Management
const views = {
    audit: document.getElementById('audit-view'),
    keywords: document.getElementById('keywords-view'),
    content: document.getElementById('content-view'),
    competitors: document.getElementById('competitors-view'),
    rankings: document.getElementById('rankings-view'),
    measurement: document.getElementById('measurement-view')
};

// Navigation
document.querySelectorAll('.nav-item').forEach(btn => {
    btn.addEventListener('click', () => {
        const view = btn.dataset.view;
        
        // Update active nav
        document.querySelectorAll('.nav-item').forEach(b => b.classList.remove('active'));
        btn.classList.add('active');
        
        // Update active view
        document.querySelectorAll('.view-panel').forEach(v => v.classList.remove('active'));
        views[view].classList.add('active');
    });
});

// Loading State
function showLoading(text = 'Analyzing...') {
    const loading = document.getElementById('loading');
    loading.querySelector('.loading-text').textContent = text;
    loading.classList.add('active');
}

function hideLoading() {
    document.getElementById('loading').classList.remove('active');
}

// SEO Audit
document.getElementById('start-audit').addEventListener('click', async () => {
    const url = document.getElementById('audit-url').value;
    
    if (!url) {
        alert('Please enter a URL to audit');
        return;
    }
    
    showLoading('Running SEO audit...');
    
    try {
        const response = await fetch(`${API_URL}/api/seo-audit`, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json'
            },
            body: JSON.stringify({ url })
        });
        
        const data = await response.json();
        
        if (!response.ok) throw new Error(data.error || `Request failed (${response.status})`);
        displayAuditResults(data);
        
        hideLoading();
        
    } catch (error) {
        console.error('Audit error:', error);
        hideLoading();
        alert('Failed to run audit. Please try again.');
    }
});

function displayAuditResults(results) {
    // Update score circle
    const scoreCircle = document.querySelector('.score-circle');
    const scoreValue = scoreCircle.querySelector('.score-value');
    const scoreFill = scoreCircle.querySelector('.score-fill');
    
    const score = results.status === 'success' && Number.isFinite(results.score) ? results.score : null;
    scoreValue.textContent = score === null ? '—' : score;
    const offset = score === null ? 339.292 : 339.292 - (339.292 * score / 100);
    scoreFill.style.strokeDashoffset = offset;
    
    // Update color based on score
    if (score === null) {
        scoreFill.style.stroke = '#94a3b8';
    } else if (score >= 90) {
        scoreFill.style.stroke = 'var(--color-success)';
    } else if (score >= 70) {
        scoreFill.style.stroke = 'var(--color-warning)';
    } else {
        scoreFill.style.stroke = 'var(--color-danger)';
    }
    
    const scoreBasis = document.getElementById('audit-score-basis');
    scoreBasis.textContent = results.score_basis || 'No audit score is available.';

    const metricData = [
        { name: 'HTTP status', value: results.technical_audit?.status_code ?? null, unit: '' },
        { name: 'Response transfer', value: results.technical_audit?.response_transfer_ms ?? null, unit: ' ms' },
        { name: 'Visible words', value: results.content_audit?.word_count ?? null, unit: '' },
        { name: 'Browser vitals', value: results.technical_audit?.missing?.includes('core_web_vitals') ? 'Unavailable' : null, unit: '' }
    ];
    
    metricData.forEach((metric, index) => {
        const card = document.querySelectorAll('.metric-card')[index];
        card.querySelector('.metric-label').textContent = metric.name;
        card.querySelector('.metric-value').textContent = metric.value === null ? 'Missing' : `${metric.value}${metric.unit}`;
        card.querySelector('.metric-fill').style.width = '0%';
    });
    
    // Compile all issues and recommendations
    const issuesList = document.getElementById('issues-list');
    let allIssues = results.issues || [];
    const performance = results.performance_audit;
    if (performance?.status === 'partial') {
        allIssues = allIssues.concat((performance.missing || []).map(name => ({
            type: 'info', severity: 'info', description: `${name.replaceAll('_', ' ')} is unavailable; no browser measurement source is connected.`
        })));
    }
    issuesList.replaceChildren();
    if (allIssues.length === 0) {
        const empty = document.createElement('div');
        empty.className = 'placeholder';
        empty.textContent = 'No audit issues were returned.';
        issuesList.append(empty);
    }
    allIssues.forEach(issue => {
        const item = document.createElement('div');
        item.className = `issue-item ${issue.severity || issue.type || 'info'}`;
        const title = document.createElement('div');
        title.className = 'issue-title';
        title.textContent = `${issue.severity || 'info'} · ${issue.type || 'measurement'}`;
        const description = document.createElement('div');
        description.className = 'issue-description';
        description.textContent = issue.description || '';
        item.append(title, description);
        issuesList.append(item);
    });
}

// Keyword Research
document.getElementById('research-keywords').addEventListener('click', async () => {
    const seedKeyword = document.getElementById('seed-keyword').value;
    const targetLine = document.getElementById('target-line').value;
    const targetName = document.getElementById('target-name').value;
    const targetLocation = document.getElementById('target-location').value;
    
    if (!seedKeyword) {
        alert('Please enter a seed keyword');
        return;
    }
    if (!targetLine) {
        alert('Choose O14 or O3 so the research is attributed to an income line');
        return;
    }
    
    showLoading('Checking demand sources...');
    
    try {
        const response = await fetch(`${API_URL}/api/keyword-research`, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json'
            },
            body: JSON.stringify({
                target_line: targetLine,
                target_name: targetName,
                seed_keyword: seedKeyword,
                target_location: targetLocation,
                language: 'en'
            })
        });
        
        const data = await response.json();
        if (!response.ok) throw new Error(data.error || `Request failed (${response.status})`);
        displayKeywordSourceStatus(data);
        hideLoading();
        
    } catch (error) {
        console.error('Keyword research error:', error);
        hideLoading();
        const status = document.getElementById('keyword-source-status');
        status.textContent = `Demand sources could not be checked: ${error.message}`;
        status.classList.add('error');
    }
});

document.getElementById('load-demand-history').addEventListener('click', async () => {
    const targetLine = document.getElementById('target-line').value;
    if (!targetLine) {
        alert('Choose O14 or O3 to load its demand research');
        return;
    }
    try {
        const response = await fetch(`${API_URL}/api/demand/research?target_line=${encodeURIComponent(targetLine)}&limit=25`);
        const data = await response.json();
        if (!response.ok) throw new Error(data.error || `Request failed (${response.status})`);
        const records = data.research || [];
        if (!records.length) {
            document.getElementById('keyword-source-status').textContent = `No archived demand research for ${targetLine}.`;
            document.getElementById('keywords-tbody').replaceChildren();
            document.getElementById('keyword-evidence').replaceChildren();
            return;
        }
        const latest = records[0];
        displayKeywordSourceStatus(latest);
        document.getElementById('keyword-source-status').textContent = `${records.length} archived ${targetLine} research runs · latest ${latest.seed_keyword} · ${latest.observed_at}`;
    } catch (error) {
        const status = document.getElementById('keyword-source-status');
        status.textContent = `Demand archive could not be read: ${error.message}`;
        status.classList.add('error');
    }
});

function displayKeywordSourceStatus(result) {
    const status = document.getElementById('keyword-source-status');
    status.classList.remove('error');
    const providerCost = Number.isFinite(Number(result.provider_cost_usd)) ? `$${Number(result.provider_cost_usd).toFixed(2)} USD` : 'unmeasured';
    const reason = result.reason || `Demand status: ${result.status || 'unknown'}`;
    status.textContent = `${reason} Research ID: ${result.research_id || 'unarchived'}. Provider charges: ${providerCost}. ${result.cost_note || ''}`.trim();
    const tbody = document.getElementById('keywords-tbody');
    tbody.replaceChildren();
    for (const source of result.sources || []) {
        const row = document.createElement('tr');
        for (const value of [source.name, source.status, source.reason]) {
            const cell = document.createElement('td');
            cell.textContent = value || '';
            row.appendChild(cell);
        }
        tbody.appendChild(row);
    }

    const evidence = document.getElementById('keyword-evidence');
    evidence.replaceChildren();
    const metrics = document.getElementById('keyword-metrics');
    metrics.replaceChildren();
    for (const item of result.keyword_metrics || []) {
        const card = document.createElement('article');
        card.className = 'keyword-evidence-item';
        const heading = document.createElement('strong');
        heading.textContent = `${item.keyword || 'Keyword'} · ${item.name || 'metric'}`;
        const details = document.createElement('p');
        const value = Number.isFinite(item.value) ? `${item.value}${item.unit ? ` ${item.unit}` : ''}` : 'Missing';
        const scope = [item.location, item.language, item.period_start && item.period_end ? `${item.period_start}–${item.period_end}` : null].filter(Boolean).join(' · ');
        const seed = item.seed_keyword && item.seed_keyword !== item.keyword ? `idea for ${item.seed_keyword}` : null;
        details.textContent = `${value}${seed ? ` · ${seed}` : ''} · ${item.provider || 'provider unknown'}${scope ? ` · ${scope}` : ''} · observed ${item.observed_at || 'date unknown'} · cost ${Number.isFinite(item.provider_cost_usd) ? `$${item.provider_cost_usd.toFixed(2)} USD` : 'unreported'}${item.cost_note ? ` · ${item.cost_note}` : ''}`;
        const source = document.createElement('a');
        try {
            const parsed = new URL(item.source_url);
            if (parsed.protocol === 'https:' || parsed.protocol === 'http:') {
                source.href = parsed.href;
                source.target = '_blank';
                source.rel = 'noopener noreferrer';
                source.textContent = 'Provider documentation';
            }
        } catch (_) { /* display provenance without creating an unsafe link */ }
        card.append(heading, details);
        if (source.href) card.append(source);
        metrics.appendChild(card);
    }
    for (const item of result.evidence || []) {
        let url;
        try { url = new URL(item.url); } catch (_) { continue; }
        if (url.protocol !== 'https:' && url.protocol !== 'http:') continue;

        const card = document.createElement('article');
        card.className = 'keyword-evidence-item';
        const link = document.createElement('a');
        link.href = url.href;
        link.target = '_blank';
        link.rel = 'noopener noreferrer';
        link.textContent = item.title || item.url;
        const details = document.createElement('div');
        details.className = 'measurement-status';
        const position = item.category === 'community' ? `${item.discussion_count || 0} comments` : `position ${item.position || '?'}`;
        const updated = item.source_updated_at ? ` · updated ${item.source_updated_at}` : '';
        details.textContent = `${item.category || 'search'} · ${position} · ${item.engine || 'engine unknown'}${updated}`;
        const snippet = document.createElement('p');
        snippet.textContent = item.snippet || '';
        card.append(link, details, snippet);
        evidence.appendChild(card);
    }
    if (!tbody.children.length) {
        const row = document.createElement('tr');
        row.className = 'placeholder-row';
        const cell = document.createElement('td');
        cell.colSpan = 3;
        cell.textContent = 'No provider returned source evidence.';
        row.appendChild(cell);
        tbody.appendChild(row);
    }
}

// Content Optimization
const contentBody = document.getElementById('content-body');
const wordCountEl = document.getElementById('word-count');
const readingTimeEl = document.getElementById('reading-time');
const keywordDensityEl = document.getElementById('keyword-density');

contentBody.addEventListener('input', () => {
    const text = contentBody.value;
    const words = text.trim().split(/\s+/).filter(w => w.length > 0);
    const wordCount = words.length;
    const readingTime = Math.ceil(wordCount / 200);
    
    wordCountEl.textContent = wordCount;
    readingTimeEl.textContent = `${readingTime} min`;
    
    // Calculate keyword density
    const targetKeyword = document.getElementById('target-keyword').value.toLowerCase();
    if (targetKeyword && wordCount > 0) {
        const keywordCount = text.toLowerCase().split(targetKeyword).length - 1;
        const density = ((keywordCount / wordCount) * 100).toFixed(1);
        keywordDensityEl.textContent = `${density}%`;
    }
});

document.getElementById('analyze-content').addEventListener('click', () => {
    const suggestions = document.getElementById('content-suggestions');
    const targetKeyword = document.getElementById('target-keyword').value;
    const title = document.getElementById('page-title').value;
    const metaDesc = document.getElementById('meta-description').value;
    
    const suggestionsList = [];
    
    if (!title) {
        suggestionsList.push({
            icon: '⚠️',
            text: 'Add a page title (50-60 characters recommended)'
        });
    } else if (!title.toLowerCase().includes(targetKeyword.toLowerCase()) && targetKeyword) {
        suggestionsList.push({
            icon: '💡',
            text: 'Include your target keyword in the title'
        });
    }
    
    if (!metaDesc) {
        suggestionsList.push({
            icon: '⚠️',
            text: 'Add a meta description (150-160 characters recommended)'
        });
    } else if (metaDesc.length > 160) {
        suggestionsList.push({
            icon: '📏',
            text: `Meta description is ${metaDesc.length} characters (aim for 150-160)`
        });
    }
    
    const wordCount = parseInt(wordCountEl.textContent);
    if (wordCount < 300) {
        suggestionsList.push({
            icon: '📝',
            text: 'Consider adding more content (300+ words recommended)'
        });
    }
    
    if (suggestionsList.length === 0) {
        suggestionsList.push({
            icon: '✅',
            text: 'Great job! Your content is well-optimized.'
        });
    }
    
    suggestions.innerHTML = suggestionsList.map(s => `
        <div class="suggestion-card">
            <span class="suggestion-icon">${s.icon}</span>
            <span>${s.text}</span>
        </div>
    `).join('');
});

// Rankings Tracking
document.getElementById('add-tracking').addEventListener('click', async () => {
    const keyword = document.getElementById('track-keyword').value;
    const url = document.getElementById('track-url').value;
    
    if (!keyword) {
        alert('Please enter a keyword to track');
        return;
    }
    
    try {
        const response = await fetch(`${API_URL}/api/rank-tracking`, {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json'
            },
            body: JSON.stringify({ keyword, url })
        });
        
        const data = await response.json();
        
        // Add to table
        const tbody = document.getElementById('rankings-tbody');
        const placeholderRow = tbody.querySelector('.placeholder-row');
        if (placeholderRow) {
            placeholderRow.remove();
        }
        
        const newRow = document.createElement('tr');
        newRow.innerHTML = `
            <td><strong>${keyword}</strong></td>
            <td>--</td>
            <td>--</td>
            <td>${url || 'Not specified'}</td>
            <td>${new Date().toLocaleDateString()}</td>
        `;
        tbody.appendChild(newRow);
        
        // Clear inputs
        document.getElementById('track-keyword').value = '';
        document.getElementById('track-url').value = '';
        
        // Update stats
        const currentCount = tbody.querySelectorAll('tr').length;
        document.querySelector('.stat-card .stat-value').textContent = currentCount;
        
    } catch (error) {
        console.error('Tracking error:', error);
        alert('Failed to add keyword tracking. Please try again.');
    }
});

// Initialize
document.addEventListener('DOMContentLoaded', () => {
    // Set initial view
    document.querySelector('.nav-item[data-view="audit"]').click();
});

// Measurement hub: every number comes from the archived adapter response.
// Missing sources are displayed as missing rather than replaced with estimates.
const measurementProperty = document.getElementById('measurement-property');
const measurementStatus = document.getElementById('measurement-status');
const metricValue = (nodeId, value, suffix = '') => {
    const node = document.getElementById(nodeId);
    node.textContent = value === undefined || value === null ? 'Missing' : `${value}${suffix}`;
};
function sourceStatus(source) {
    if (!source || source.status === 'missing') return source?.reason ? `Missing · ${source.reason}` : 'Missing';
    return source.status === 'fixture' ? 'Fixture data · synthetic' : `Source · ${source.status || 'available'}`;
}
function setMeasurementMessage(text, kind = '') {
    measurementStatus.textContent = text;
    measurementStatus.className = `measurement-status ${kind}`;
}
async function loadMeasurement() {
    setMeasurementMessage('Reading the durable archive…');
    try {
        const response = await fetch(`${API_URL}/api/measurement/summary?property=${encodeURIComponent(measurementProperty.value)}`);
        if (!response.ok) throw new Error(response.status === 404 ? 'No archived measurements yet.' : `Archive read failed (${response.status}).`);
        const row = await response.json();
        const sources = row.sources || {};
        const index = sources.index_status || { status: 'missing' };
        const analytics = sources.site_analytics || { status: 'missing' };
        const search = sources.search_console || { status: 'missing' };
        const citations = sources.citations || { status: 'missing' };
        const queries = Array.isArray(search.queries) ? search.queries : [];
        const citationRows = Array.isArray(citations.citations) ? citations.citations : [];
        const tbody = document.getElementById('measurement-queries');
        tbody.replaceChildren();
        if (!queries.length) {
            const tr = document.createElement('tr'); const td = document.createElement('td');
            td.colSpan = 4; td.textContent = sourceStatus(search); tr.appendChild(td); tbody.appendChild(tr);
        } else for (const item of queries) {
            const tr = document.createElement('tr');
            for (const value of [item.query, item.clicks, item.impressions, item.position]) { const td = document.createElement('td'); td.textContent = value ?? 'Missing'; tr.appendChild(td); }
            tbody.appendChild(tr);
        }
        metricValue('measurement-indexed', index.indexed, ' pages');
        document.getElementById('measurement-index-state').textContent = index.status === 'missing' ? sourceStatus(index) : `${index.not_indexed ?? 'Missing'} not indexed · ${sourceStatus(index)}`;
        metricValue('measurement-sessions', analytics.sessions);
        document.getElementById('measurement-engaged').textContent = analytics.status === 'missing' ? sourceStatus(analytics) : `${analytics.engaged_sessions ?? 'Missing'} engaged · ${sourceStatus(analytics)}`;
        metricValue('measurement-clicks', queries.reduce((sum, item) => sum + (Number(item.clicks) || 0), 0));
        const impressions = queries.reduce((sum, item) => sum + (Number(item.impressions) || 0), 0);
        document.getElementById('measurement-impressions').textContent = queries.length ? `${impressions} impressions · ${sourceStatus(search)}` : sourceStatus(search);
        metricValue('measurement-citations', citations.status === 'missing' ? null : citationRows.length);
        document.getElementById('measurement-citations-status').textContent = sourceStatus(citations);
        const list = document.getElementById('measurement-citation-list'); list.replaceChildren();
        if (!citationRows.length) { const li = document.createElement('li'); li.textContent = sourceStatus(citations); list.appendChild(li); }
        else for (const citation of citationRows) {
            const li = document.createElement('li'); const label = document.createElement('strong'); label.textContent = citation.source || 'Unnamed source';
            const detail = document.createElement('span'); detail.textContent = `${citation.url || 'URL missing'} · ${citation.observed_at || 'date missing'} · ${citation.kind || 'kind missing'}`;
            li.append(label, detail); list.appendChild(li);
        }
        document.getElementById('measurement-date').textContent = `${row.date} · collected ${new Date(row.collected_at).toLocaleString()}`;
        document.getElementById('measurement-provider').textContent = `Provider: ${row.provider} · ${row.status}`;
        document.getElementById('measurement-analytics-source').textContent = `Analytics: ${sourceStatus(analytics)}`;
        const current = await fetch(`${API_URL}/api/measurement/provider`).then(r => r.json());
        document.getElementById('provider-select').value = current.provider;
        setMeasurementMessage(`${row.property} · ${row.status === 'fixture' ? 'Fixture archive; no connected search accounts.' : row.status}`, row.status === 'fixture' ? 'notice' : '');
    } catch (error) {
        setMeasurementMessage(error.message || 'Could not read the archive.', 'error');
    }
}
measurementProperty.addEventListener('change', loadMeasurement);
document.querySelector('.nav-item[data-view="measurement"]').addEventListener('click', loadMeasurement);
document.getElementById('measurement-refresh').addEventListener('click', async () => {
    setMeasurementMessage('Collecting yesterday’s fixture readings…');
    try {
        const response = await fetch(`${API_URL}/api/measurement/collect`, { method: 'POST' });
        if (!response.ok) throw new Error(await response.text());
        await loadMeasurement();
    } catch (error) { setMeasurementMessage(error.message || 'Collection failed.', 'error'); }
});
document.getElementById('provider-swap').addEventListener('click', async () => {
    try {
        const response = await fetch(`${API_URL}/api/measurement/provider`, { method: 'POST', headers: {'Content-Type':'application/json'}, body: JSON.stringify({provider:document.getElementById('provider-select').value}) });
        if (!response.ok) throw new Error(await response.text());
        await fetch(`${API_URL}/api/measurement/collect`, { method: 'POST' });
        await loadMeasurement();
    } catch (error) { setMeasurementMessage(error.message || 'Provider swap failed.', 'error'); }
});
document.getElementById('measurement-check').addEventListener('click', async () => {
    const url = document.getElementById('measurement-check-url').value;
    const output = document.getElementById('measurement-alert'); output.textContent = 'Checking URL…'; output.className = 'measurement-alert';
    try {
        const response = await fetch(`${API_URL}/api/measurement/check-url`, { method: 'POST', headers: {'Content-Type':'application/json'}, body: JSON.stringify({url}) });
        if (!response.ok) throw new Error(await response.text());
        const result = await response.json();
        output.textContent = result.alert_raised ? `404 alert recorded for ${result.url}` : `HTTP ${result.status} · no 404 alert`;
        output.classList.toggle('alerted', result.alert_raised);
    } catch (error) { output.textContent = error.message || 'URL check failed.'; output.classList.add('error'); }
});

// Evidence-backed targeting score
const demandScoreFactors = [
    ['demand', 'Demand'],
    ['intent', 'Intent'],
    ['winnability', 'Winnability'],
    ['line_value', 'Income line value'],
    ['ai_absorption_risk', 'AI absorption risk']
];
const scoreFactorRoot = document.getElementById('demand-score-factors');
for (const [key, label] of demandScoreFactors) {
    const row = document.createElement('div');
    row.className = 'demand-factor-row';
    const heading = document.createElement('label');
    heading.textContent = label;
    heading.htmlFor = `score-${key}-value`;
    const value = document.createElement('input');
    value.type = 'number';
    value.id = `score-${key}-value`;
    value.min = '0';
    value.max = '1';
    value.step = '0.01';
    value.placeholder = '0–1';
    const rationale = document.createElement('input');
    rationale.id = `score-${key}-rationale`;
    rationale.placeholder = 'Why this rating?';
    const evidence = document.createElement('input');
    evidence.id = `score-${key}-evidence`;
    evidence.placeholder = 'research:<ID> or archived evidence URL';
    row.append(heading, value, rationale, evidence);
    scoreFactorRoot.appendChild(row);
}

document.getElementById('save-demand-score').addEventListener('click', async () => {
    const targetLine = document.getElementById('target-line').value;
    const seedKeyword = document.getElementById('seed-keyword').value.trim();
    const status = document.getElementById('demand-score-status');
    if (!targetLine || !seedKeyword) {
        status.textContent = 'Choose an income line and enter the seed keyword before saving a score.';
        return;
    }
    const factors = {};
    for (const [key] of demandScoreFactors) {
        const rawValue = document.getElementById(`score-${key}-value`).value;
        const factor = {
            rationale: document.getElementById(`score-${key}-rationale`).value.trim(),
            evidence: document.getElementById(`score-${key}-evidence`).value.split(',').map(value => value.trim()).filter(Boolean)
        };
        if (rawValue !== '') factor.value = Number(rawValue);
        factors[key] = factor;
    }
    status.textContent = 'Saving score...';
    try {
        const response = await fetch(`${API_URL}/api/demand/score`, {
            method: 'POST', headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({
                target_line: targetLine,
                target_name: document.getElementById('target-name').value.trim(),
                seed_keyword: seedKeyword,
                candidate_count: Number(document.getElementById('score-candidate-count').value || 0),
                ...factors
            })
        });
        const data = await response.json();
        if (!response.ok) throw new Error(data.error || `Request failed (${response.status})`);
        const score = data.score_0_to_100 === undefined ? 'unscored' : Number(data.score_0_to_100).toFixed(2);
        const missing = (data.missing || []).join(', ');
        const audit = (data.factors?.evidence_audit || []).map(item => `${item.factor}=${item.status} (${item.evidence_count || 0}${item.comparison_count ? `; ${item.candidate_coverage || 0}/${item.comparison_count} candidates` : ''})`).join(', ');
        status.textContent = `${data.status}: ${score}${missing ? ` · missing: ${missing}` : ''}${audit ? ` · evidence audit: ${audit}` : ''} · ${data.meaning || ''}`;
    } catch (error) {
        status.textContent = `Score could not be saved: ${error.message}`;
    }
});

document.getElementById('load-demand-scores').addEventListener('click', async () => {
    const targetLine = document.getElementById('target-line').value;
    const status = document.getElementById('demand-score-status');
    if (!targetLine) {
        status.textContent = 'Choose O14 or O3 before loading scores.';
        return;
    }
    try {
        const response = await fetch(`${API_URL}/api/demand/scores?target_line=${encodeURIComponent(targetLine)}&limit=25`);
        const data = await response.json();
        if (!response.ok) throw new Error(data.error || `Request failed (${response.status})`);
        const records = data.scores || [];
        status.textContent = records.length
            ? records.map(record => `${record.seed_keyword}: ${record.status}${record.score_0_to_100 === undefined ? '' : ` ${Number(record.score_0_to_100).toFixed(2)}`} · ${record.observed_at}`).join('\n')
            : `No saved scores for ${targetLine}.`;
    } catch (error) {
        status.textContent = `Scores could not be loaded: ${error.message}`;
    }
});

const forecastCandidateSets = [
    {
        line: 'O14',
        candidates: [
            {name: 'O14 R1 n8n workflow fix', query: 'n8n execution debugging'},
            {name: 'O14 R14 n8n workflow check API for agents', query: 'n8n workflow validation lint'}
        ]
    },
    {
        line: 'O3',
        candidates: [
            {name: 'O3 N06 crochet instruction', query: 'beginner crochet book stitches techniques'},
            {name: 'O3 N15 gratitude journal', query: 'five minute gratitude journal prompts'},
            {name: 'O3 N07 large print Sudoku', query: 'large print sudoku puzzle book for adults'}
        ]
    }
];
const forecastOutput = document.getElementById('candidate-forecast-plans');
document.getElementById('create-candidate-forecast-plans').addEventListener('click', async (event) => {
    const button = event.currentTarget;
    button.disabled = true;
    forecastOutput.textContent = 'Creating dated comparison plans…';
    try {
        const created = [];
        for (const set of forecastCandidateSets) {
            const names = set.candidates.map(candidate => candidate.name);
            for (const candidate of set.candidates) {
                const response = await fetch(`${API_URL}/api/demand/forecasts`, {
                    method: 'POST', headers: {'Content-Type': 'application/json'},
                    body: JSON.stringify({
                        target_line: set.line,
                        target_name: candidate.name,
                        seed_keyword: candidate.query,
                        comparison_set: names
                    })
                });
                const data = await response.json();
                if (!response.ok) throw new Error(data.error || `Request failed (${response.status})`);
                created.push(data);
            }
        }
        forecastOutput.textContent = created.map(plan =>
            `${plan.target_line} · ${plan.target_name} · compare ${plan.compare_at} · ${plan.status} · ${plan.comparison_count} candidates\n` +
            `Expected: impressions ${plan.expected_impressions ?? 'missing'}, clicks ${plan.expected_clicks ?? 'missing'}, conversions ${plan.expected_conversions ?? 'missing'}\n` +
            `Provider cost: ${plan.provider_cost_usd ?? 'unmeasured'} · ${plan.cost_note}\n` +
            `Missing: ${(plan.missing_inputs || []).join('; ')}`
        ).join('\n\n');
    } catch (error) {
        forecastOutput.textContent = `Forecast plan could not be created: ${error.message}`;
    } finally {
        button.disabled = false;
    }
});

document.getElementById('load-candidate-forecast-plans').addEventListener('click', async () => {
    forecastOutput.textContent = 'Loading dated comparison plans…';
    try {
        const results = [];
        for (const line of ['O14', 'O3']) {
            const response = await fetch(`${API_URL}/api/demand/forecasts?target_line=${line}&limit=100`);
            const data = await response.json();
            if (!response.ok) throw new Error(data.error || `Request failed (${response.status})`);
            results.push(...(data.forecasts || []));
        }
        forecastOutput.textContent = results.length
            ? results.map(plan => `${plan.target_line} · ${plan.target_name} · compare ${plan.compare_at} · ${plan.status} · ${plan.comparison_count} candidates · provider cost ${plan.provider_cost_usd ?? 'unmeasured'} · missing: ${(plan.missing_inputs || []).join('; ')}`).join('\n')
            : 'No dated forecast plans have been recorded.';
    } catch (error) {
        forecastOutput.textContent = `Forecast plans could not be loaded: ${error.message}`;
    }
});
