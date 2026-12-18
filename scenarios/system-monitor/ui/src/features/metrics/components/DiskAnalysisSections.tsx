import { ActionButton } from '../../../shared/components/ActionButton';
import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { Select } from '@vrooli/react-component-library/Select/2';
import { Button } from '@vrooli/react-component-library/Button/2';
import { DetailSection } from './MetricDetailViews';
import type { DiskDetailResponse } from '../../../types';
import type { DiskScanState } from '../diskScanState';

interface DiskAnalysisSectionsProps {
  result: DiskDetailResponse | null;
  scan: DiskScanState;
  mount: string;
  depth: number;
  includeFiles: boolean;
  loading: boolean;
  onDepthChange: (value: string) => void;
  onRefresh: () => void;
  onFindLargeFiles: () => void;
  onStop: () => void;
  onRetry: () => void;
  onInspectRoot: () => void;
}

export function DiskAnalysisSections({
  result, scan, mount, depth, includeFiles, loading,
  onDepthChange, onRefresh, onFindLargeFiles, onStop, onRetry, onInspectRoot,
}: DiskAnalysisSectionsProps) {
  const failure = scan.status === 'failed' || scan.status === 'stopped' ? scan : null;
  const active = scan.status === 'running' ? scan.request : null;
  const inspecting = active && !active.volumesOnly;
  const showResults = result || inspecting || (failure && !failure.request.volumesOnly);
  const topDirectories = result?.topDirectories ?? [];
  const largestFiles = result?.largestFiles ?? [];
  const directoryUnavailable = result?.notes.some(note => note.startsWith('Directory attribution is unavailable')) ?? false;
  const filesUnavailable = result?.notes.some(note => note.startsWith('Largest-file attribution is unavailable')) ?? false;

  return <>
    {result?.notes.length ? (
      <DetailSection id="analysis-notes" title="Analysis notes">
        <SurfaceCard className="disk-analysis-notes flex-col-gap-sm">
          {result.notes.map((note, index) => <div className="disk-analysis-note" key={`${note}-${String(index)}`}>• {note}</div>)}
        </SurfaceCard>
      </DetailSection>
    ) : null}

    <DetailSection id="directory-scan" title="Directory scan">
      <SurfaceCard className="flex-col-gap-md">
        {!result && !inspecting && <p className="text-muted">Scan {mount} to find which folders use the most space. Files stay on this machine.</p>}
        <label className="analysis-select-label flex-col-gap-sm text-xs text-secondary">
          Depth
          <Select value={String(depth)} onValueChange={onDepthChange} disabled={loading} options={[
            { value: '1', label: 'Top-level directories' },
            { value: '2', label: 'Include first sub-level' },
            { value: '3', label: 'Include two sub-levels' },
            { value: '4', label: 'Deep scan (slower)' },
          ]} />
        </label>
        <div className="analysis-btn-row flex flex-wrap gap-sm">
          <ActionButton type="button" onClick={onRefresh} disabled={loading} variant="primary">{inspecting ? 'Scanning…' : result ? 'Refresh Scan' : 'Scan directories'}</ActionButton>
          <ActionButton type="button" onClick={onFindLargeFiles} disabled={loading} variant="secondary">{includeFiles ? 'Rescan Largest Files' : 'Find Largest Files (>50MB)'}</ActionButton>
          {inspecting && <ActionButton type="button" onClick={onStop} variant="danger">Stop scan</ActionButton>}
        </div>
        {inspecting && <div role="status" aria-live="polite" className="text-dim-xs">Scanning {active.mount} · depth {active.depth}{active.includeFiles ? ' · large files' : ''}</div>}
      </SurfaceCard>
    </DetailSection>

    {failure && (
      <DetailSection id="analysis-error" title="Analysis could not be completed" initiallyOpen>
        <SurfaceCard className="disk-analysis-error" role="alert">
          {failure.request.volumesOnly ? <p>Couldn’t read volumes for {failure.request.mount}. {failure.message}</p> : <p>Disk analysis was not completed for {failure.request.mount} at depth {failure.request.depth}{failure.request.includeFiles ? ' with large-file discovery' : ''}: {failure.message}</p>}
          {result
            ? <p>Still showing the last successful results for {result.activeMount || mount} at depth {result.depth}{result.largestFiles.length > 0 ? ', including large files' : ''}. This failed request did not replace them.</p>
            : <p>No successful scan is available yet.</p>}
          <ActionButton type="button" onClick={onRetry}>{failure.request.volumesOnly ? 'Retry volumes' : 'Retry this scan'}</ActionButton>
          {!result && failure.request.mount !== '/' && <Button type="button" onClick={onInspectRoot} disabled={loading} variant="secondary" size="sm" shape="square">Inspect the root mount instead</Button>}
        </SurfaceCard>
      </DetailSection>
    )}

    {showResults && <>
    <DetailSection id="top-directories" title="Top directories">
      <SurfaceCard className="flex-col-gap-md">
        <div className="card-subtitle">Largest paths · {mount} · depth {depth}</div>
        {loading && topDirectories.length === 0 ? <div className="text-muted">Analyzing directory usage...</div>
          : topDirectories.length ? <div className="overflow-x-auto"><table className="data-table">
            <thead><tr><th>Path</th><th>Size</th></tr></thead>
            <tbody>{topDirectories.map(entry => <tr key={entry.path}><td className="text-bright">{entry.path}</td><td className="text-accent disk-analysis-size">{entry.sizeHuman}</td></tr>)}</tbody>
          </table></div>
          : <div className="text-muted">{directoryUnavailable
            ? 'Directory results are unavailable; see the analysis notes for the read failure.'
            : !result ? 'No successful directory scan is available for this request.' : 'No directories exceeded the scan threshold at this depth.'}</div>}
      </SurfaceCard>
    </DetailSection>

    <DetailSection id="largest-files" title="Largest files">
      <SurfaceCard className="flex-col-gap-md">
        <div className="card-subtitle">Over 50 MiB · {mount}</div>
        {includeFiles ? largestFiles.length ? <div className="overflow-x-auto"><table className="data-table">
          <thead><tr><th>File</th><th>Size</th></tr></thead>
          <tbody>{largestFiles.map(entry => <tr key={entry.path}><td className="text-bright">{entry.path}</td><td className="text-accent disk-analysis-size">{entry.sizeHuman}</td></tr>)}</tbody>
        </table></div> : loading ? <div className="text-muted">Scanning for large files...</div>
          : <div className="text-muted">{filesUnavailable
            ? 'Largest-file results are unavailable; see the analysis notes for the read failure.'
            : !result ? 'No successful largest-file scan is available for this request.' : 'No files above 50 MiB were detected in this mount.'}</div>
          : <div className="text-muted">Run a large-file scan to view results.</div>}
      </SurfaceCard>
    </DetailSection>
    </>}
  </>;
}
