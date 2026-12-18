import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { serializeConfigForBrowser } from '../validation/selector-config';

export const RECORDING_VERSION = '3.0.0';
export const DEFAULT_RECORDING_BINDING_NAME = '__vrooli_recordAction';

let source: string | undefined;
export function clearScriptCache(): void {
  source = undefined;
}

export function generateRecordingInitScript(bindingName = DEFAULT_RECORDING_BINDING_NAME): string {
  source ??= readFileSync(join(__dirname, 'browser-scripts', 'recording-script.js'), 'utf-8')
    .replace('__RECORDING_VERSION__', RECORDING_VERSION)
    .replace('__INJECTED_CONFIG__', () => serializeConfigForBrowser());
  return source.replace('__INJECTED_BINDING_NAME__', () => JSON.stringify(bindingName));
}

/** Playwright evaluates these commands inside each selected frame. */
export function generateActivationScript(id: string): string {
  return `window.__vrooli_recording_control('start', ${JSON.stringify(id)})`;
}

export function generateDeactivationScript(): string {
  return "window.__vrooli_recording_control?.('stop')";
}
