import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { useSignIn } from '../../../shared/signIn/useSignIn';
import { useForensicsSummary } from '../hooks/useForensicsSummary';
import { AutohealChecksPanel } from '../components/AutohealChecksPanel';
import { BootHistoryTimeline } from '../components/BootHistoryTimeline';
import { LastShutdownCard } from '../components/LastShutdownCard';
import { MCESummaryCard } from '../components/MCESummaryCard';
import { PstoreArtifactList } from '../components/PstoreArtifactList';
import { ActionButton } from '../../../shared/components/ActionButton';
import { PageHeader } from '@vrooli/react-component-library/PageHeader/2';
import { LoadingSkeleton } from '../../../shared/components/LoadingSkeleton';
import './ForensicsPage.css';


export const ForensicsPage = () => {
  const { summary, isLoading: isAsking, error, lastReceivedAt, refresh } = useForensicsSummary();
  const { waiting } = useSignIn();
  const isLoading = isAsking && !waiting;

  return (
    <section className="forensics-page">
      <PageHeader title="Crash Forensics" titleTestId="system-monitor-forensics" actions={(
        <ActionButton type="button" onClick={() => { void refresh(); }} disabled={isLoading}>
          {isLoading ? 'Refreshing…' : 'Refresh'}
        </ActionButton>
      )} />

      <p className="text-xs text-muted page-context">Host evidence can predate the selected range.</p>

      {error && (
        <SurfaceCard className="forensics-page__error" role="alert">
          <h3 className="section-heading">Forensics refresh failed</h3>
          <p>{error}</p>
          {lastReceivedAt
            ? <p>Showing the last summary received at {new Date(lastReceivedAt).toLocaleString()}. Event timestamps shown in the evidence remain those reported by their sources.</p>
            : <p>No successful summary has been received yet.</p>}
          <ActionButton type="button"  onClick={() => { void refresh(); }} disabled={isLoading}>
            {isLoading ? 'Refreshing…' : 'Retry Forensics'}
          </ActionButton>
        </SurfaceCard>
      )}

      {!summary && isLoading && (
        <LoadingSkeleton className="forensics-grid" variant="card" count={5} />
      )}

      {summary && (
        <div className="forensics-grid">
          <LastShutdownCard envelope={summary.bootHistory} />
          <MCESummaryCard envelope={summary.mce} />
          <PstoreArtifactList envelope={summary.pstore} />
          <BootHistoryTimeline envelope={summary.bootHistory} />
          <AutohealChecksPanel envelope={summary.autoheal} />
        </div>
      )}
    </section>
  );
};
