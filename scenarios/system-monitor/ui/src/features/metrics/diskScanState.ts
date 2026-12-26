export interface DiskScanRequest {
  mount: string;
  depth: number;
  includeFiles: boolean;
  volumesOnly?: boolean;
}

export type DiskScanState =
  | { status: 'idle' }
  | { status: 'running'; request: DiskScanRequest }
  | { status: 'failed' | 'stopped'; request: DiskScanRequest; message: string };

export type DiskScanAction =
  | { type: 'start'; request: DiskScanRequest }
  | { type: 'succeed' }
  | { type: 'fail'; message: string }
  | { type: 'stop' };

export const initialDiskScanState: DiskScanState = { status: 'idle' };

/** Keep request identity and outcome together; the caller guards late responses. */
export function diskScanReducer(state: DiskScanState, action: DiskScanAction): DiskScanState {
  switch (action.type) {
    case 'start':
      return { status: 'running', request: action.request };
    case 'succeed':
      return initialDiskScanState;
    case 'fail':
      return state.status === 'running'
        ? { status: 'failed', request: state.request, message: action.message }
        : state;
    case 'stop':
      return state.status === 'running'
        ? { status: 'stopped', request: state.request, message: 'Scan stopped before it completed. The last successful results remain available.' }
        : state;
  }
}
