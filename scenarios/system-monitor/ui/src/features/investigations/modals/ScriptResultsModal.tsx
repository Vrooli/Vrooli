import { CheckCircle, XCircle, Clock, Terminal } from 'lucide-react';
import { DialogBody, DialogContent, DialogHeader, DialogRoot, DialogTitle } from '@vrooli/react-component-library/Dialog/1';
import type { ScriptExecution } from '../../../types';
import { ScriptExecutionStatus } from '../../../types';
import { timestampDate } from '@bufbuild/protobuf/wkt';
import { formatDurationSeconds } from '../../../shared/utils/formatters';
import { ActionButton } from '../../../shared/components/ActionButton';
import './ScriptModal.css';

interface ScriptResultsModalProps {
  isOpen: boolean;
  execution?: ScriptExecution;
  onClose: () => void;
  outcomeUnknown?: boolean;
  onAcknowledgeOutcome?: () => void;
}

export const ScriptResultsModal = ({ isOpen, execution, onClose, outcomeUnknown = false, onAcknowledgeOutcome }: ScriptResultsModalProps) => {
  if (!execution) return null;

  const stdoutContent = execution.stdout || execution.output || '';
  const stderrContent = outcomeUnknown ? '' : execution.stderr || execution.error || '';

  const statusPresentation = () => {
    switch (execution.status) {
      case ScriptExecutionStatus.COMPLETED:
        return execution.exitCode === 0 && !execution.timedOut
          ? { icon: <CheckCircle size={20} />, className: 'text-success' }
          : { icon: <XCircle size={20} />, className: 'text-error' };
      case ScriptExecutionStatus.FAILED:
        return { icon: <XCircle size={20} />, className: 'text-error' };
      case ScriptExecutionStatus.RUNNING:
        return { icon: <Clock size={20} />, className: 'text-warning' };
      default:
        return { icon: <Terminal size={20} />, className: 'script-modal__info' };
    }
  };
  const status = statusPresentation();

  const formatDuration = () => {
    if (typeof execution.durationSeconds === 'number') {
      return formatDurationSeconds(execution.durationSeconds);
    }

    if (!execution.startedAt) return 'Unknown';

    const start = timestampDate(execution.startedAt);
    const end = execution.completedAt ? timestampDate(execution.completedAt) : new Date();
    const duration = Math.round((end.getTime() - start.getTime()) / 1000);
    return formatDurationSeconds(duration);
  };

  return (
    <DialogRoot open={isOpen} onOpenChange={open => { if (!open) onClose(); }} fullScreenMobile contentClassName="system-monitor-modal system-monitor-modal--md">
      <DialogContent>
      <DialogTitle className="rcl-visually-hidden">Script execution results</DialogTitle>
      <DialogHeader onClose={onClose}>
        <div className="icon-text gap-md">
          <span className={status.className}>{status.icon}</span>
          <div>
            <h3 className="script-modal__title">
              Script Execution Results
            </h3>
            <p className="m-0 text-dim-sm">
              Script: {execution.scriptId} | {outcomeUnknown ? 'Execution ID not confirmed' : `Execution ID: ${execution.executionId}`}
            </p>
            {execution.executionMode && (
              <p className="text-dim-xs">Execution path: {execution.executionMode}{execution.skipReason ? ` — ${execution.skipReason}` : ''}</p>
            )}
          </div>
        </div>
      </DialogHeader>

      <DialogBody>
      {/* Execution Summary */}
      <div className="execution-summary script-modal__summary">
        <div className="detail-grid detail-grid-md gap-lg">
          <div className="summary-stat">
            <span className="summary-stat-label">Status:</span>
            <span className={`summary-stat-value script-modal__status ${status.className}`}>
              {outcomeUnknown ? 'Outcome unknown' : execution.status}
            </span>
          </div>

          {execution.exitCode !== undefined && (
            <div className="summary-stat">
              <span className="summary-stat-label">Exit Code:</span>
              <span className={`summary-stat-value script-modal__code ${execution.exitCode === 0 ? 'text-success' : 'text-error'}`}>
                {execution.exitCode}
              </span>
            </div>
          )}

          <div className="summary-stat">
            <span className="summary-stat-label">Duration:</span>
            <span className="summary-stat-value script-modal__duration">
              {formatDuration()}
            </span>
          </div>

          {execution.timedOut !== undefined && (
            <div className="summary-stat">
              <span className="summary-stat-label">Timed Out:</span>
              <span className={`summary-stat-value ${execution.timedOut ? 'text-error' : 'text-bright'}`}>
                {execution.timedOut ? 'Yes' : 'No'}
              </span>
            </div>
          )}

          <div className="summary-stat">
            <span className="summary-stat-label">Started:</span>
            <span className="script-modal__started">
              {execution.startedAt ? timestampDate(execution.startedAt).toLocaleString() : 'Unknown'}
            </span>
          </div>
        </div>
      </div>
      {outcomeUnknown && (
        <div className="error-banner" role="alert">
          <p>The service did not confirm this run. Check recent runs before starting another.</p>
          {onAcknowledgeOutcome && (
            <ActionButton type="button" onClick={onAcknowledgeOutcome}>
              I checked run history; allow another run
            </ActionButton>
          )}
        </div>
      )}
      {/* Modal Body - Output */}
      <div className="modal-body__fill">

        {/* Output Section */}
        {stdoutContent && (
          <div className="script-modal__output">
            <div className="output-header icon-text script-modal__output-header">
              <Terminal size={16} />
              <span>Script Output</span>
              <span className="script-modal__line-count">
                {stdoutContent.split('\n').length} lines
              </span>
            </div>

            <div className="output-content script-modal__output-content">
              {stdoutContent}
            </div>
          </div>
        )}

        {/* Error Section */}
        {stderrContent && (
          <div className={`script-modal__stderr ${stdoutContent ? 'script-modal__stderr--separated' : ''}`}>
            <div className="error-header icon-text script-modal__stderr-header">
              <XCircle size={16} />
              <span>Error Output</span>
            </div>

            <div className="error-content script-modal__stderr-content">
              {stderrContent}
            </div>
          </div>
        )}

        {/* No Output Message */}
        {!outcomeUnknown && !stdoutContent && !stderrContent && execution.status === ScriptExecutionStatus.RUNNING && (
          <div className="script-modal__empty">
            <div className="text-center">
              <Clock size={48} className="mb-md" />
              <div>Script is still running...</div>
              <div className="script-modal__elapsed">
                Started {formatDuration()} ago
              </div>
            </div>
          </div>
        )}

        {!stdoutContent && !stderrContent && execution.status !== ScriptExecutionStatus.RUNNING && (
          <div className="script-modal__empty">
            No output available
          </div>
        )}
      </div>
      </DialogBody>
      </DialogContent>
    </DialogRoot>
  );
};
