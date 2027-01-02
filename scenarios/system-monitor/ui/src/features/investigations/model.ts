import type { InvestigationAgentState } from '../../types';

export interface UnknownSpawnOutcome {
  requestId: string;
  message: string;
  readback: 'checking' | 'ready' | 'failed';
  currentAgent: InvestigationAgentState | null;
  readbackError?: string;
}
