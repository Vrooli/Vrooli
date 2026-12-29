import { renderHook, act, waitFor } from '@testing-library/react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { create } from '@bufbuild/protobuf';
import { ScriptExecutionStatus } from '../../../types';
import { useScriptExecution } from './useScriptExecution';
import { REQUEST_DEADLINE_MS } from '../../../shared/asyncRequest';
import { SignInFirst } from '../../../shared/signIn/SignInFirst';
import { InvestigationScriptSchema } from '@vrooli/proto-types/system-monitor/v1/scripts/scripts_pb';
import { SCRIPT_EXECUTION_DEADLINE_MS } from './useScriptExecution';

const mocks = vi.hoisted(() => ({ protoFetch: vi.fn() }));
vi.mock('../../../shared/api/apiFetch', () => ({ protoFetch: mocks.protoFetch }));

const script = create(InvestigationScriptSchema, {
  id: 'disk-check',
  name: 'Disk check',
  description: 'Inspect disk pressure',
  category: 'storage',
  author: 'system',
  enabled: true,
  executionMode: 'native',
});

describe('useScriptExecution', () => {
  beforeEach(() => {
    vi.useRealTimers();
    mocks.protoFetch.mockReset();
  });
  afterEach(() => vi.useRealTimers());

  it('opens and closes the editor and results modals with the requested context', () => {
    const { result } = renderHook(() => useScriptExecution());
    expect(result.current.modalState.scriptEditor.isOpen).toBe(false);
    act(() => { result.current.openScriptEditor(script, 'echo ok', 'edit'); });
    expect(result.current.modalState.scriptEditor).toMatchObject({ isOpen: true, mode: 'edit', scriptId: 'disk-check', scriptContent: 'echo ok' });
    act(() => { result.current.closeScriptEditor(); });
    expect(result.current.modalState.scriptEditor.isOpen).toBe(false);
    act(() => { result.current.closeScriptResults(); });
    expect(result.current.modalState.scriptResults.isOpen).toBe(false);
  });

  it('shows a running result and replaces it with the server execution', async () => {
    const completed = {
      scriptId: 'disk-check',
      executionId: 'exec-1',
      status: ScriptExecutionStatus.COMPLETED,
      startedAt: timestampFromDate(new Date('2026-01-01T00:00:00Z')),
      completedAt: timestampFromDate(new Date('2026-01-01T00:00:01Z')),
      exitCode: 0,
      output: 'healthy',
    };
    mocks.protoFetch.mockResolvedValueOnce({ execution: completed });
    const { result } = renderHook(() => useScriptExecution());
    act(() => { result.current.openScriptEditor(script, 'echo ok', 'view'); });
    await act(async () => { await result.current.executeScript('disk-check', 'echo ok'); });
    await waitFor(() => { expect(result.current.modalState.scriptResults.execution?.status).toBe(ScriptExecutionStatus.COMPLETED); });
    expect(result.current.modalState.scriptResults).toMatchObject({ isOpen: true, scriptId: 'disk-check' });
    expect(result.current.modalState.scriptResults.execution?.executionId).toBe('exec-1');
    expect(result.current.modalState.scriptEditor.isOpen).toBe(false);
    expect(mocks.protoFetch).toHaveBeenCalledWith('/investigations/scripts/disk-check/execute', expect.anything(), expect.objectContaining({ method: 'POST', body: '{}' }));
  });

  it('sends the text of a script only when the person changed it, also after a sign-in', async () => {
    mocks.protoFetch.mockRejectedValueOnce(new SignInFirst()).mockResolvedValue({ execution: { status: ScriptExecutionStatus.COMPLETED } });
    const sent = () => (mocks.protoFetch.mock.lastCall?.[2] as { body: string }).body;
    const { result } = renderHook(() => useScriptExecution());
    act(() => { result.current.openScriptEditor(script, 'echo ok', 'edit'); });
    await act(async () => { await result.current.executeScript('disk-check', 'echo mine'); });
    expect(sent()).toBe(JSON.stringify({ content: 'echo mine' }));
    expect(result.current.modalState.scriptEditor).toMatchObject({ isOpen: true, scriptContent: 'echo mine' });
    await act(async () => { await result.current.executeScript('disk-check', 'echo mine'); });
    expect(sent()).toBe(JSON.stringify({ content: 'echo mine' }));
    act(() => { result.current.openScriptEditor(script, 'echo ok', 'view'); });
    await act(async () => { await result.current.executeScript('disk-check', 'echo ok'); });
    expect(sent()).toBe('{}');
  });

  it.each([new Error('script unavailable'), 'offline'])('holds an unconfirmed execution until its outcome is checked (%s)', async error => {
    mocks.protoFetch.mockRejectedValueOnce(error);
    const { result } = renderHook(() => useScriptExecution());
    act(() => { result.current.openScriptEditor(script, '', 'edit'); });
    await act(async () => { await result.current.executeScript('disk-check', ''); });
    expect(result.current.executionOutcomeUnknown).toBe(true);
    expect(result.current.modalState.scriptResults.execution?.status).toBe(ScriptExecutionStatus.RUNNING);
    expect(result.current.modalState.scriptEditor.isOpen).toBe(false);
  });

  it('keeps the pending result when the server returns no execution payload', async () => {
    mocks.protoFetch.mockResolvedValueOnce({ execution: undefined });
    const { result } = renderHook(() => useScriptExecution());
    await act(async () => { await result.current.executeScript('disk-check', 'echo ok'); });
    expect(result.current.modalState.scriptResults.execution?.status).toBe(ScriptExecutionStatus.RUNNING);
    expect(result.current.executionOutcomeUnknown).toBe(true);
  });

  it('keeps a timed-out execution unknown and blocks rerun until history is checked', async () => {
    vi.useFakeTimers();
    mocks.protoFetch.mockImplementation(() => new Promise(() => {}));
    const { result } = renderHook(() => useScriptExecution());
    let execution!: Promise<void>;
    act(() => { execution = result.current.executeScript('disk-check', 'echo ok'); });
    await vi.waitFor(() => { expect(mocks.protoFetch).toHaveBeenCalledOnce(); });
    expect(mocks.protoFetch).toHaveBeenCalledOnce();

    await act(async () => { await vi.advanceTimersByTimeAsync(SCRIPT_EXECUTION_DEADLINE_MS); await execution; });
    expect(result.current.executionOutcomeUnknown).toBe(true);
    expect(result.current.modalState.scriptResults.execution?.status).toBe(ScriptExecutionStatus.RUNNING);
    await act(async () => { await result.current.executeScript('disk-check', 'echo ok'); });
    expect(mocks.protoFetch).toHaveBeenCalledOnce();

    act(() => { result.current.acknowledgeExecutionOutcome(); });
    expect(result.current.executionOutcomeUnknown).toBe(false);
  });

  it('persists a script before closing the editor', async () => {
    mocks.protoFetch.mockResolvedValueOnce({});
    const { result } = renderHook(() => useScriptExecution());
    act(() => { result.current.openScriptEditor(script, 'echo ok', 'edit'); });
    await act(async () => { await result.current.saveScript(script, 'echo changed'); });
    expect(result.current.modalState.scriptEditor.isOpen).toBe(false);
    expect(mocks.protoFetch).toHaveBeenCalledWith(
      '/investigations/scripts/disk-check',
      expect.any(Function),
      expect.objectContaining({ method: 'PUT', body: JSON.stringify({ id: 'disk-check', content: 'echo changed' }) }),
    );
  });

  it('settles a stalled save instead of leaving the editor pending forever', async () => {
    vi.useFakeTimers();
    mocks.protoFetch.mockImplementation(() => new Promise(() => {}));
    const { result } = renderHook(() => useScriptExecution());
    act(() => { result.current.openScriptEditor(script, 'echo ok', 'edit'); });
    let saving!: Promise<void>;
    act(() => { saving = result.current.saveScript(script, 'echo changed'); });
    const outcome = saving.then(() => null, (error: unknown) => ({ rejected: error }));
    await vi.waitFor(() => { expect(mocks.protoFetch).toHaveBeenCalledOnce(); });

    await act(async () => { await vi.advanceTimersByTimeAsync(REQUEST_DEADLINE_MS); });
    expect(await outcome).toMatchObject({ rejected: { error: 'Request timed out' } });
    expect(result.current.modalState.scriptEditor.isOpen).toBe(true);
  });
});
