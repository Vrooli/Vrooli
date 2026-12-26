import type { CompletenessScore } from '@/types';
import { Activity, AlertCircle, Loader } from 'lucide-react';
import { Container } from '@vrooli/react-component-library/Container/1';
import './CompletenessTab.css';

interface CompletenessTabProps {
  completeness: CompletenessScore | null | undefined;
  loading?: boolean;
  error?: string | null;
  onRetry?: () => void;
}

export default function CompletenessTab({ completeness, loading, error, onRetry }: CompletenessTabProps) {
  if (loading) {
    return (
      <Container className="completeness-tab" width="content">
        <div className="completeness-tab__loading">
          <Loader size={32} className="completeness-tab__loading-icon spinning" />
          <p>Calculating completeness score...</p>
        </div>
      </Container>
    );
  }

  if (error && !completeness) {
    return (
      <Container className="completeness-tab" width="content">
        <div className="completeness-tab__error">
          <AlertCircle size={32} />
          <p>{error}</p>
          {onRetry && (
            <button type="button" className="completeness-tab__retry" onClick={onRetry}>
              Retry
            </button>
          )}
        </div>
      </Container>
    );
  }

  if (!completeness) {
    return (
      <Container className="completeness-tab" width="content">
        <div className="completeness-tab__empty">
          <Activity size={32} />
          <p>No completeness data available</p>
        </div>
      </Container>
    );
  }

  const details = Array.isArray(completeness.details) ? completeness.details : [];

  if (details.length === 0) {
    return (
      <Container className="completeness-tab" width="content">
        <div className="completeness-tab__empty">
          <Activity size={32} />
          <p>No completeness details available</p>
        </div>
      </Container>
    );
  }

  return (
    <Container className="completeness-tab" width="content">
      <pre className="completeness-tab__output">{details.join('\n')}</pre>
    </Container>
  );
}
