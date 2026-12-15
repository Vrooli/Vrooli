import { SurfaceCard } from '../../../shared/components/SurfaceCard';
import { AlertTriangle } from 'lucide-react';

interface NotProvisionedCardProps {
  title: string;
  reason?: string;
}

export const NotProvisionedCard = ({ title, reason }: NotProvisionedCardProps) => (
  <SurfaceCard className="p-md">
    <div className="flex-row-center gap-sm mb-sm">
      <AlertTriangle size={16} className="text-muted" />
      <span className="font-bold">{title}</span>
    </div>
    <div className="text-sm text-muted">
      {reason || 'Not provisioned on this host.'}
    </div>
  </SurfaceCard>
);
