const API_URL = `${window.location.protocol}//${window.location.host}`;

export function selectDueWorkItem(snapshot, itemId, expectedSnapshotRevision) {
    if (!snapshot || snapshot.schema_version !== 1 || snapshot.contract !== 'seo.due-work' ||
        snapshot.source_id !== 'seo-optimizer' || !Array.isArray(snapshot.items)) {
        throw new Error('SEO Optimizer returned an unsupported owner-work snapshot.');
    }
    if (!Number.isSafeInteger(snapshot.snapshot_revision) || snapshot.snapshot_revision < 1) {
        throw new Error('SEO Optimizer returned an invalid snapshot revision.');
    }
    if (snapshot.snapshot_revision !== expectedSnapshotRevision) {
        throw new Error(`The selected snapshot revision ${expectedSnapshotRevision} is no longer current (current: ${snapshot.snapshot_revision}). Reload the owner link to view the current record.`);
    }
    const item = snapshot.items.find((candidate) => candidate.id === itemId);
    if (!item) throw new Error(`No SEO owner work item with ID “${itemId}” exists in snapshot revision ${expectedSnapshotRevision}.`);

    // Return only the manager-approved owner-UI fields. In particular, do not
    // carry owner_route, source_revision, portfolio_ref, or evidence_uri into
    // the rendered record.
    return {
        snapshot: {
            contract: snapshot.contract,
            source_id: snapshot.source_id,
            snapshot_revision: snapshot.snapshot_revision,
            observed_at: snapshot.observed_at,
            completeness: snapshot.completeness,
            freshness: snapshot.freshness
        },
        item: {
            id: item.id,
            revision: item.revision,
            status: item.status,
            semantic_type: item.semantic_type,
            summary: item.summary,
            due_at: item.due_at,
            due_meaning: item.due_meaning,
            timezone: item.timezone,
            date_precision: item.date_precision,
            updated_at: item.updated_at
        }
    };
}

export function renderDueWorkRecord(document, record) {
    const { snapshot, item } = record;
    const set = (id, value, fallback = 'Not set') => {
        document.getElementById(id).textContent = value === undefined || value === null || value === '' ? fallback : String(value);
    };
    set('item-summary', item.summary, 'No summary was provided.');
    set('item-id', item.id);
    set('item-revision', item.revision);
    set('snapshot-revision', snapshot.snapshot_revision);
    set('item-status', item.status);
    set('item-type', item.semantic_type);
    set('due-meaning', item.due_meaning);
    const due = item.due_at ? `${item.due_at}${item.date_precision === 'date' && item.timezone ? ` (${item.timezone} calendar date)` : ''}` : '';
    set('due-value', due);
    set('observed-at', snapshot.observed_at);
    set('updated-at', item.updated_at);
    set('snapshot-coverage', snapshot.completeness);
    set('snapshot-freshness', snapshot.freshness);
}

export async function loadDueWorkDetail({ document, location, fetchImpl = fetch }) {
    const status = document.getElementById('detail-status');
    const recordNode = document.getElementById('detail-record');
    const itemId = decodeURIComponent(location.pathname.split('/').filter(Boolean).at(-1) || '');
    const rawRevision = new URLSearchParams(location.search).get('snapshot_revision');
    const expectedRevision = /^[1-9][0-9]*$/.test(rawRevision || '') ? Number(rawRevision) : NaN;

    try {
        if (!/^[A-Za-z0-9][A-Za-z0-9._-]{0,119}$/.test(itemId) || !Number.isSafeInteger(expectedRevision)) {
            throw new Error('This owner link needs a valid work ID and positive snapshot_revision.');
        }
        const response = await fetchImpl(`${API_URL}/api/v1/due-work`, { cache: 'no-store' });
        if (!response.ok) {
            if (response.status === 401 || response.status === 403) {
                throw new Error('The SEO due-work record is protected. This UI route uses the existing snapshot API and needs its approved seo-optimizer:read service authority; this page does not create or supply that authority.');
            }
            throw new Error(`SEO owner work is unavailable (HTTP ${response.status}).`);
        }
        const selected = selectDueWorkItem(await response.json(), itemId, expectedRevision);
        renderDueWorkRecord(document, selected);
        status.textContent = `Loaded ${selected.item.id} from the current ${selected.snapshot.contract} snapshot.`;
        status.dataset.state = 'ready';
        recordNode.hidden = false;
    } catch (error) {
        status.textContent = error instanceof Error ? error.message : 'SEO owner work is unavailable.';
        status.dataset.state = 'error';
        recordNode.hidden = true;
    }
}

if (typeof document !== 'undefined' && document.getElementById('detail-status')) {
    loadDueWorkDetail({ document, location: window.location });
}
