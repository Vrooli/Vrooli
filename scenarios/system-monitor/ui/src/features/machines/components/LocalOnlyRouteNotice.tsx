import { Alert } from '@vrooli/react-component-library/Alert/1';
import { ActionButton } from '../../../shared/components/ActionButton';

interface LocalOnlyRouteNoticeProps {
  workspace: string;
  machineName: string;
  onViewThisComputer: () => void;
  onBackToOverview: () => void;
}

export function LocalOnlyRouteNotice({
  workspace,
  machineName,
  onViewThisComputer,
  onBackToOverview,
}: LocalOnlyRouteNoticeProps) {
  return (
    <Alert
      tone="info"
      title={`${workspace} is local only`}
      description={`No ${workspace.toLowerCase()} data is available for ${machineName}.`}
      actions={(
        <>
          <ActionButton type="button" variant="primary" onClick={onViewThisComputer}>Switch to this computer</ActionButton>
          <ActionButton type="button" onClick={onBackToOverview}>Back to Overview</ActionButton>
        </>
      )}
    />
  );
}
