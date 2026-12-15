import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import type { ForensicsEnvelope, PstoreReport } from '../types';
import { NotProvisionedCard } from './NotProvisionedCard';

interface PstoreArtifactListProps {
  envelope: ForensicsEnvelope<PstoreReport>;
}

export const PstoreArtifactList = ({ envelope }: PstoreArtifactListProps) => {
  if (!envelope.available || !envelope.data) {
    return <NotProvisionedCard title="Pstore Artifacts" reason={envelope.reason} />;
  }
  const { path, entries } = envelope.data;
  return (
    <SurfaceCard className="p-md">
      <div className="font-bold mb-sm">
        Pstore Artifacts
      </div>
      <div className="text-xs text-muted mb-sm">
        {path}
      </div>
      {entries.length === 0 ? (
        <div className="text-sm text-muted">
          No artifacts. (No panic captured since last boot — this is the healthy state.)
        </div>
      ) : (
        <div className="forensics-table-scroll" role="region" aria-label="Pstore artifact details" tabIndex={0}>
          <table className="data-table forensics-pstore__table">
            <thead>
              <tr>
                <th className="text-left">Name</th>
                <th className="text-left">Kind</th>
                <th className="text-right">Size</th>
                <th className="text-left">Modified</th>
              </tr>
            </thead>
            <tbody>
              {entries.map((e) => (
                <tr key={e.name}>
                  <td>{e.name}</td>
                  <td>{e.kind}</td>
                  <td className="text-right">{e.size}</td>
                  <td>{e.modified ? new Date(e.modified).toLocaleString() : '—'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </SurfaceCard>
  );
};
