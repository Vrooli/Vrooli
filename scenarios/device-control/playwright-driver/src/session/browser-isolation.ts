import type { SessionSpec } from '../types';

// Chromium CDP Tracing is process-wide even when invoked on a page CDP session.
// Bind its mode to the execution before any admission or reuse decision.
export function traceMode(spec: SessionSpec) {
  const monitor = spec.permission_profile?.app_monitor_trace === true;
  if (spec.required_capabilities?.performance_trace) return monitor ? 'conflict' : 'performance';
  return monitor ? 'monitor' : 'none';
}

export function extensionDebugging(spec: SessionSpec): boolean {
  return (
    spec.workspace_extensions !== undefined ||
    spec.permission_profile?.extension_install === true ||
    spec.permission_profile?.extension_load === true
  );
}

export function needsDedicatedBrowser(spec: SessionSpec): boolean {
  return traceMode(spec) !== 'none' || extensionDebugging(spec);
}
