import { Alert } from '@vrooli/react-component-library/Alert/1';
import { writeClipboardText } from '@vrooli/react-component-library/CopyIconButton/1';
import { PageHeader } from '@vrooli/react-component-library/PageHeader/2';
import { lazy, Suspense, useEffect, useRef, useState } from 'react';
import { fetchBoots, fetchUnits } from '../api';
import { LogsFilterControls } from '../components/LogsFilterControls';
import { LogTable } from '../components/LogTable';
import { PriorityBadge } from '../components/PriorityBadge';
import { RefreshControl } from '../components/RefreshControl';
import { ActionButton } from '../../../shared/components/ActionButton';
import { useLogQuery } from '../hooks/useLogQuery';
import { initialState, type LogQueryState } from '../hooks/logQueryReducer';
import { filtersFromLogUrl, logUrlWithFilters } from '../urlState';
import { useLogStream } from '../hooks/useLogStream';
import { emptyFilters, type BootRecord, type LogEntry } from '../types';
import { CopyByHand } from '../../../shared/components/CopyByHand';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { useSignIn } from '../../../shared/signIn/useSignIn';
import { useTimeRange } from '../../../shared/time/TimeRangeContext';
import { appShellMain, appShellScrollTop, setAppShellScrollTop } from '../../../shared/dom/appShellScroll';
import { useMediaQuery } from '@vrooli/react-component-library/useMediaQuery/1';
import '../logs.css';

const JsonEvidenceReader = lazy(() => import('../../../shared/components/JsonEvidenceReader').then(module => ({ default: module.JsonEvidenceReader })));

type RouteSnapshot = {
  range: { since: string; until: string };
  query: LogQueryState;
  selected: LogEntry | null;
  paused: boolean;
  atTop: boolean;
  readerOpen: boolean;
  pageScroll: number;
  readerListScroll: number;
  tableScroll: number;
};

// This local-only page is unmounted by route navigation. Keep its reading
// position in memory for the current app session, never in persistent storage.
let routeSnapshot: RouteSnapshot | undefined;
// Small browser/assistive-technology adjustments to the header do not move
// the reader away from the live edge. Larger page scrolls still pause it.
const PAGE_TOP_TOLERANCE = 24;
const readPageScroll = appShellScrollTop;
const setPageScroll = setAppShellScrollTop;
export const clearLogsRouteSnapshot = () => { routeSnapshot = undefined; };

export const LogsPage = () => {
  const { range, paused: globalPaused } = useTimeRange();
  const [{ restored, urlQuery, rangeReset }] = useState(() => {
    const filters = filtersFromLogUrl(window.location.search);
    // A linked time window takes precedence over the previous reader and its cursor.
    const requested = logUrlWithFilters('', '', filters);
    const linked = Boolean(requested) &&
      (!routeSnapshot || requested !== logUrlWithFilters('', '', routeSnapshot.query.filters));
    const rangeReset = !linked && !!routeSnapshot &&
      (routeSnapshot.range.since !== range.since || routeSnapshot.range.until !== range.until);
    return {
      restored: linked || rangeReset ? undefined : routeSnapshot,
      rangeReset,
      urlQuery: { ...initialState, filters: rangeReset ? { ...emptyFilters, since: range.since, until: range.until } : filters },
    };
  });
  const [previousPause] = useState(() => routeSnapshot?.paused ?? false);
  const query = useLogQuery(range, restored?.query ?? urlQuery, !!restored?.query);
  const [units, setUnits] = useState<string[]>([]);
  const [boots, setBoots] = useState<BootRecord[]>([]);
  const [selected, setSelected] = useState<LogEntry | null>(restored?.selected ?? null);
  const [readerOpen, setReaderOpen] = useState(restored?.readerOpen ?? false);
  const [rawOpen, setRawOpen] = useState(false);
  const [resuming, setResuming] = useState(false);
  const phone = useMediaQuery('(max-width: 48rem)');
  const { waiting } = useSignIn();
  const { cancel, cancelBackground } = query;
  const wasGlobalPaused = useRef(globalPaused);
  const listScroll = useRef(restored?.readerListScroll ?? 0);
  const scrollListToTop = useRef<(() => void) | null>(null);
  const scrollListToOffset = useRef<((offset: number) => void) | null>(null);
  const readListOffset = useRef<(() => number) | null>(null);
  const pageScroll = useRef(restored?.pageScroll ?? 0);
  const tableScroll = useRef(restored?.tableScroll ?? 0);
  const snapshotRef = useRef<RouteSnapshot | undefined>(undefined);

  useEffect(() => {
    const onPop = () => {
      if (rawOpen) {
        setRawOpen(false);
        requestAnimationFrame(() => document.querySelector<HTMLButtonElement>('.log-detail__raw')?.focus());
        return;
      }
      if (!readerOpen) return;
      setReaderOpen(false);
      requestAnimationFrame(() => {
        setPageScroll(listScroll.current);
        scrollListToOffset.current?.(tableScroll.current);
        requestAnimationFrame(() => document.querySelector<HTMLButtonElement>('.log-row__select[aria-pressed="true"]')?.focus({ preventScroll: true }));
      });
    };
    window.addEventListener('popstate', onPop);
    return () => { window.removeEventListener('popstate', onPop); };
  }, [readerOpen, rawOpen]);

  const selectEntry = (entry: LogEntry) => {
    tableScroll.current = readListOffset.current?.() ?? tableScroll.current;
    setSelected(entry);
    query.cancel();
    stream.setAtTop(false);
    if (phone) {
      listScroll.current = readPageScroll();
      window.history.pushState({ ...window.history.state, vegaLogReader: true }, '');
      setReaderOpen(true);
    }
  };
  const closeReader = () => {
    if (window.history.state?.vegaLogReader) window.history.back();
    else setReaderOpen(false);
  };
  const openRaw = () => {
    window.history.pushState({ ...window.history.state, vegaLogRaw: true }, '');
    setRawOpen(true);
  };
  const closeRaw = () => {
    if (window.history.state?.vegaLogRaw) window.history.back();
    else setRawOpen(false);
  };

  useEffect(() => {
    const controller = new AbortController();
    void (async () => {
      try {
        const [u, b] = await Promise.all([fetchUnits(controller.signal), fetchBoots(controller.signal)]);
        if (controller.signal.aborted) return;
        if (u.available && u.units) setUnits(u.units.sort());
        if (b.available && b.boots) setBoots(b.boots);
      } catch {
        /* picker autocomplete is best-effort; logs page still works without it */
      }
    })();
    return () => { controller.abort(); };
  }, []);

  const stream = useLogStream({
    enabled: !globalPaused,
    initialPaused: restored?.paused ?? previousPause,
    initialAtTop: restored?.atTop,
    onTick: () => {
      void query.refreshBackground();
    },
  });
  const { atTop, setAtTop } = stream;

  useEffect(() => {
    const wasPaused = wasGlobalPaused.current;
    wasGlobalPaused.current = globalPaused;
    if (globalPaused && !wasPaused) cancel();
    if (!globalPaused && wasPaused && atTop && !stream.paused) {
      setResuming(true);
      void query.refreshBackground().finally(() => { setResuming(false); });
    }
  }, [globalPaused, cancel, atTop, stream.paused, query.refreshBackground]);

  const { filters, cursorStack, currentCursor, nextCursor, entries, isLoading, error, available, reason, loadedPage, retryFilters, retryCursorStack } = query;
  useEffect(() => {
    const target = logUrlWithFilters(window.location.pathname, window.location.search, filters);
    const current = `${window.location.pathname}${window.location.search}`;
    if (target !== current) window.history.replaceState(window.history.state, '', target);
  }, [filters]);
  snapshotRef.current = { range: { since: range.since, until: range.until }, query: { filters, cursorStack, currentCursor, nextCursor, entries, isLoading, error, available, reason, loadedPage, retryFilters, retryCursorStack }, selected, paused: stream.paused, atTop, readerOpen, pageScroll: pageScroll.current, readerListScroll: listScroll.current, tableScroll: tableScroll.current };
  useEffect(() => () => {
    if (snapshotRef.current) routeSnapshot = { ...snapshotRef.current, pageScroll: pageScroll.current, readerListScroll: listScroll.current, tableScroll: tableScroll.current };
  }, []);
  useEffect(() => {
    if (!restored) return;
    if (restored.readerOpen && phone && !window.history.state?.vegaLogReader) window.history.pushState({ ...window.history.state, vegaLogReader: true }, '');
    requestAnimationFrame(() => { setPageScroll(restored.pageScroll); });
  }, []); // Restore once when this route is mounted.

  useEffect(() => {
    const onScroll = () => {
      const scrollTop = readPageScroll();
      pageScroll.current = scrollTop;
      if (scrollTop > PAGE_TOP_TOLERANCE && atTop) {
        cancelBackground();
        setAtTop(false);
      }
    };
    const shell = appShellMain();
    if (!shell) return;
    shell.addEventListener('scroll', onScroll, { passive: true });
    return () => { shell.removeEventListener('scroll', onScroll); };
  }, [cancelBackground, atTop, setAtTop]);

  const onPageBack = () => { query.prevPage(); };
  const onPageForward = () => { query.nextPage(); };
  const showingPreviousQuery = !!query.loadedPage && query.loadedPage.filters !== query.filters;
  const showLogTable = query.entries.length > 0 || query.isLoading
    || (!!query.loadedPage && query.available && !query.error);
  const selectedOffPage = !!selected && !query.entries.some(entry => entry === selected || (!!entry.cursor && entry.cursor === selected.cursor));

  return (
    <section className="logs-page">
      <div hidden={rawOpen || (phone && readerOpen)}>
      <PageHeader title="Logs" titleTestId="system-monitor-logs" actions={(
        <RefreshControl
          paused={stream.paused || globalPaused}
          globalPaused={globalPaused}
          onTogglePause={() => {
            if (!stream.paused) query.cancel();
            else if (stream.atTop && !globalPaused) {
              setResuming(true);
              void query.refreshBackground().finally(() => { setResuming(false); });
            }
            stream.setPaused(!stream.paused);
          }}
          onRefresh={() => void query.refresh()}
          isLoading={query.isLoading && !waiting}
          atTop={stream.atTop}
        />
      )} />

      <details className="logs-filters" open={!phone || undefined}>
      <summary>Filters</summary>
      <LogsFilterControls
        filters={query.filters}
        units={units}
        boots={boots}
        onChange={query.setFilter}
        onReset={query.resetFilters}
      />
      </details>

      <p className="text-xs text-muted logs-query-context" aria-label="Current log query">
        {range.label}
        {query.filters.units.length > 0 && ` · ${query.filters.units.join(', ')}`}
        {query.filters.priority && ` · Priority ${query.filters.priority}`}
        {query.filters.boot && ` · Boot ${query.filters.boot}`}
        {query.filters.grep && ` · Grep ${query.filters.grep}`}
        {query.filters.kernel && ' · Kernel only'}
        {query.filters.limit !== 200 && ` · Limit ${query.filters.limit}`}
      </p>
      {rangeReset && <p role="status" className="text-xs text-muted">The shared time range changed while away; the previous log query and selection were reset.</p>}
      {(stream.paused || globalPaused || !stream.atTop || query.cursorStack.length > 0) && <div className="logs-follow-status">
        {(stream.paused || globalPaused || !stream.atTop) && <p role="status" className="text-xs text-muted">
          Log updates paused{query.entries[0]?.timestamp ? ` · latest shown: ${query.entries[0].timestamp}` : ''}. Host collection continues.
        </p>}
        {(!stream.atTop || query.cursorStack.length > 0) && <ActionButton type="button" onClick={() => {
          void query.returnToLatest().then(ok => {
            if (ok) { scrollListToTop.current?.(); setPageScroll(0); stream.setAtTop(true); }
          });
        }} variant="secondary">Return to latest</ActionButton>}
      </div>}
      {resuming && !stream.paused && stream.atTop && !globalPaused && <p role="status" className="text-xs text-muted">Fetching latest log entries…</p>}

      {/* A failed request and an unavailable source are different facts and
          previously rendered as the same neutral card, leaving the severity
          carried by the sentence alone. */}
      {query.error && (
        <Alert
          tone="danger"
          title="Could not load this page"
          descriptionAs="div"
          description={(
            <>
              <p>{query.error}</p>
              <p>{query.loadedPage ? 'The last loaded page is retained.' : 'The query has not returned a page.'} Retry the query or change the filters.</p>
              {query.cursorStack.length > 0 && <p>If the cursor no longer works, Return to latest restarts this interval; your position may change.</p>}
            </>
          )}
          actions={(
            <>
              <ActionButton type="button" onClick={query.retryFailed}>{query.retryCursorStack === undefined ? 'Retry query' : query.retryCursorStack.length > query.cursorStack.length ? 'Retry older' : 'Retry newer'}</ActionButton>
              {query.loadedPage && <ActionButton type="button" onClick={query.restoreLoaded}>Back to last loaded page</ActionButton>}
            </>
          )}
        />
      )}

      {!query.available && query.reason && (
        <Alert
          tone="info"
          title="Logs unreadable on this host"
          description={query.reason}
          actions={query.loadedPage ? <ActionButton type="button" onClick={query.restoreLoaded}>Back to last loaded page</ActionButton> : undefined}
        />
      )}
      {showingPreviousQuery && query.loadedPage && <p role="status" className="text-xs text-muted">
        Showing last loaded page {query.loadedPage.cursorStack.length + 1}: {query.loadedPage.filters.units.join(', ') || 'all units'} · priority {query.loadedPage.filters.priority || 'any'} · {query.loadedPage.filters.since || 'any start'} to {query.loadedPage.filters.until || 'any end'} · boot {query.loadedPage.filters.boot || 'all'} · grep {query.loadedPage.filters.grep || 'none'} · {query.loadedPage.filters.kernel ? 'kernel only' : 'all sources'} · limit {query.loadedPage.filters.limit}. The current query is shown above.
      </p>}
      {query.retryFilters && !showingPreviousQuery && <ActionButton type="button" onClick={query.retryPreviousQuery} variant="secondary">Retry previous query</ActionButton>}

      <div className="logs-reader-layout mt-md">
        <div>
        {showLogTable && <LogTable entries={query.entries} loading={query.isLoading && query.entries.length === 0} initialScrollOffset={restored?.tableScroll} scrollToOffsetRef={scrollListToOffset} readScrollOffsetRef={readListOffset} onScrollOffset={offset => { if (!rawOpen && !(phone && readerOpen)) tableScroll.current = offset; }} onScrollTopChange={(atTop) => {
          if (!atTop && stream.atTop) { query.cancelBackground(); stream.setAtTop(false); }
        }} onSelect={selectEntry} selected={selected} scrollToTopRef={scrollListToTop} />}
        {!showLogTable && !query.error && !query.reason && <SurfaceCard className="p-md text-sm text-muted" role="status">Waiting for the first log page.</SurfaceCard>}
        </div>
        {!phone && selected && <div>{selectedOffPage && <p className="text-xs text-muted">Selected entry is from a previously loaded page.</p>}<LogDetail entry={selected} onRaw={openRaw} /></div>}
      </div>

      {/* How many there are isn't known before the sign-in. */}
      {(!waiting || query.loadedPage) && <div className="logs-pagination flex-row-center">
        <ActionButton
          type="button"
          onClick={onPageBack}
          disabled={showingPreviousQuery || query.isLoading || query.cursorStack.length === 0}
          variant="secondary"
        >
          ← Newer
        </ActionButton>
        <ActionButton
          type="button"
          onClick={onPageForward}
          disabled={showingPreviousQuery || query.isLoading || !query.nextCursor}
          variant="secondary"
        >
          Older →
        </ActionButton>
        <span className="text-xs text-muted">
          {query.entries.length} entries · page {(query.loadedPage?.cursorStack.length ?? 0) + 1}
        </span>
      </div>}
      </div>
      {phone && readerOpen && !rawOpen && selected && <LogDetail entry={selected} onBack={closeReader} onRaw={openRaw} />}
      {rawOpen && selected?.raw && <Suspense fallback={<p role="status">Loading JSON reader…</p>}>
        <JsonEvidenceReader title="Journal metadata" value={selected.raw} description={`${selected.hostname || 'Local machine'} · ${selected.timestamp || 'Time not reported'}`} onClose={closeRaw} />
      </Suspense>}
    </section>
  );
};

function LogDetail({ entry, onBack, onRaw }: { entry: LogEntry; onBack?: () => void; onRaw: () => void }) {
  const heading = useRef<HTMLHeadingElement>(null);
  const copyRequest = useRef(0);
  const [copyStatus, setCopyStatus] = useState('');
  const [byHand, setByHand] = useState(false);
  const validTime = !!entry.timestamp && Number.isFinite(new Date(entry.timestamp).getTime());
  useEffect(() => { if (onBack) heading.current?.focus(); }, [onBack]);
  useEffect(() => { setCopyStatus(''); setByHand(false); return () => { copyRequest.current += 1; }; }, [entry]);
  const copyMessage = async () => {
    if (!entry.message) return;
    const request = ++copyRequest.current;
    setCopyStatus('Copying message…');
    const copied = await writeClipboardText(entry.message);
    if (copyRequest.current !== request) return;
    setCopyStatus(copied ? 'Message copied' : '');
    setByHand(!copied);
  };
  const fields: Array<[string, string]> = [
    ['Machine', entry.hostname || 'Not reported'], ['Unit', entry.unit || entry.userUnit || entry.identifier || 'Not reported'],
    ['Process ID', entry.pid == null ? 'Not reported' : String(entry.pid)], ['Boot', entry.bootId || 'Not reported'],
    ['Timestamp', entry.timestamp || 'Not reported'], ['Priority', String(entry.priority)], ['Cursor', entry.cursor || 'Not reported'],
  ];
  return <SurfaceCard className="log-detail" role="article" aria-label="Selected log entry">
    {onBack && <ActionButton type="button" onClick={onBack} variant="secondary">← Back to logs</ActionButton>}
    <h2 ref={heading} tabIndex={onBack ? -1 : undefined}>Log entry</h2>
    <div className="log-detail__identity">
      <time dateTime={validTime ? entry.timestamp : undefined}>{validTime ? entry.timestamp : entry.timestamp ? 'Time unrecognized' : 'Time not reported'}</time>
      <PriorityBadge priority={entry.priority} />
    </div>
    <p className="log-detail__unit">{entry.unit || entry.userUnit || entry.identifier || 'System'}</p>
    <h3>Message</h3>
    <pre className="log-detail__message">{entry.message || entry.raw || 'No message reported'}</pre>
    <div className="log-detail__actions">
      {entry.message && <ActionButton type="button" onClick={() => { void copyMessage(); }} variant="secondary">Copy message</ActionButton>}
      {entry.raw?.trimStart().startsWith('{') && <ActionButton type="button" className="log-detail__raw" onClick={onRaw} variant="secondary">Raw metadata</ActionButton>}
      <span role="status" className="text-xs text-muted">{copyStatus}</span>
      {byHand && entry.message && <CopyByHand text={entry.message} label="Message to copy" />}
    </div>
    <h3>Entry details</h3>
    <dl>{fields.map(([label, value]) => <div key={label}><dt>{label}</dt><dd>{value}</dd></div>)}</dl>
  </SurfaceCard>;
}
