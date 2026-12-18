import { fireEvent, screen, waitFor } from '@testing-library/react';
import { create } from '@bufbuild/protobuf';
import { renderWithProviders as render } from '../../../test-utils/renderWithProviders';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { describe, expect, it, vi } from 'vitest';
import { ScriptEditorModal } from './ScriptEditorModal';
import { ScriptResultsModal } from './ScriptResultsModal';
import { ScriptExecutionStatus } from '../../../types';
import type { ScriptExecution } from '../../../types';
import { InvestigationScriptSchema, ScriptExecutionSchema } from '@vrooli/proto-types/system-monitor/v1/scripts/scripts_pb';

vi.mock('../../../shared/components/LazyScriptHighlighter', () => ({ ScriptHighlighter: ({ content }: { content: string }) => <pre>{content}</pre> }));

const script = create(InvestigationScriptSchema, {
  id: 'check', name: 'Check', description: 'Check system', category: 'performance', author: 'test', enabled: true,
});
const ts = timestampFromDate(new Date('2026-01-01T00:00:00Z'));

describe('investigation modals', () => {
  it('views, edits, executes, and saves scripts', async () => {
    const onClose = vi.fn();
    const onExecute = vi.fn().mockResolvedValue(undefined);
    const onSave = vi.fn().mockResolvedValue(undefined);
    render(<ScriptEditorModal isOpen script={script} scriptContent="echo ok" mode="view" onClose={onClose} onExecute={onExecute} onSave={onSave} />);
    expect(screen.getByText('Check')).toBeInTheDocument();
    fireEvent.click(screen.getByTitle('Edit Script'));
    expect(screen.getByDisplayValue('echo ok')).toBeInTheDocument();
    fireEvent.change(screen.getByDisplayValue('echo ok'), { target: { value: 'echo changed' } });
    fireEvent.click(screen.getByTitle('Execute Script'));
    await waitFor(() => { expect(onExecute).toHaveBeenCalledWith('check', 'echo changed'); });
    fireEvent.click(screen.getByTitle('Save Script'));
    await waitFor(() => { expect(onSave).toHaveBeenCalledWith(expect.objectContaining({ id: 'check' }), 'echo changed'); });
    fireEvent.click(screen.getByTestId('overlays.dialog.close'));
    expect(onClose).toHaveBeenCalled();
  });

  it('creates a script with metadata and supports no-op execute guards', () => {
    const onSave = vi.fn().mockResolvedValue(undefined);
    render(<ScriptEditorModal isOpen mode="create" onClose={vi.fn()} onExecute={vi.fn()} onSave={onSave} />);
    expect(screen.getByText('New Investigation Script')).toBeInTheDocument();
    const scriptId = screen.getByRole('textbox', { name: 'Script ID' });
    expect(scriptId).toHaveAttribute('placeholder', 'script-name');
    expect(scriptId).toHaveAttribute('data-rcl-input', 'true');
    fireEvent.change(screen.getByRole('textbox', { name: 'Name' }), { target: { value: 'New check' } });
    expect(screen.getByRole('textbox', { name: 'Description' })).toHaveAttribute('data-rcl-textarea', 'true');
    const textboxes = screen.getAllByRole('textbox');
    const editor = textboxes[textboxes.length - 1];
    if (!editor) throw new Error('script editor textbox was not rendered');
    expect(editor).toHaveAccessibleName('Script Code');
    fireEvent.change(editor, { target: { value: 'echo new' } });
    fireEvent.click(screen.getByTitle('Save Script'));
    expect(onSave).toHaveBeenCalled();
  });

  it('shows save failures in the editor and leaves retry available', async () => {
    const onSave = vi.fn().mockRejectedValue({ error: 'Request timed out' });
    render(<ScriptEditorModal isOpen script={script} scriptContent="echo ok" mode="view" onClose={vi.fn()} onExecute={vi.fn()} onSave={onSave} />);

    fireEvent.click(screen.getByTitle('Edit Script'));
    fireEvent.click(screen.getByTitle('Save Script'));

    expect(await screen.findByRole('alert')).toHaveTextContent('Save not confirmed: Request timed out. Retry to confirm.');
    expect(screen.getByTitle('Save Script')).toBeEnabled();
    expect(screen.getByDisplayValue('echo ok')).toBeInTheDocument();
  });

  it('resets the shared editor when switching from a loaded script to a blank draft', () => {
    const { rerender } = render(<ScriptEditorModal isOpen script={script} scriptContent="old source" mode="view" onClose={vi.fn()} onExecute={vi.fn()} />);
    expect(screen.getByText('old source')).toBeInTheDocument();

    rerender(<ScriptEditorModal isOpen mode="create" scriptContent="" onClose={vi.fn()} onExecute={vi.fn()} />);
    expect(screen.getByRole('textbox', { name: 'Script ID' })).toHaveValue('');
    expect(screen.getByRole('textbox', { name: 'Name' })).toHaveValue('');
    const textboxes = screen.getAllByRole('textbox');
    expect(textboxes[textboxes.length - 1]).toHaveValue('');
  });

  it('renders completed, failed, running, timed-out, and empty results', () => {
    const base: ScriptExecution = create(ScriptExecutionSchema, { scriptId: 'check', executionId: 'exec', startedAt: ts });
    const { rerender } = render(<ScriptResultsModal isOpen execution={{ ...base, status: ScriptExecutionStatus.COMPLETED, exitCode: 0, output: 'ok', durationSeconds: 2 }} onClose={vi.fn()} />);
    expect(screen.getByText('Script Output')).toBeInTheDocument();
    expect(screen.getByText('2s')).toBeInTheDocument();
    rerender(<ScriptResultsModal isOpen execution={{ ...base, status: ScriptExecutionStatus.FAILED, exitCode: 1, error: 'bad' }} onClose={vi.fn()} />);
    expect(screen.getByText('Error Output')).toBeInTheDocument();
    rerender(<ScriptResultsModal isOpen execution={{ ...base, status: ScriptExecutionStatus.RUNNING }} onClose={vi.fn()} />);
    expect(screen.getByText('Script is still running...')).toBeInTheDocument();
    rerender(<ScriptResultsModal isOpen execution={{ ...base, status: ScriptExecutionStatus.COMPLETED, exitCode: 1, timedOut: true }} onClose={vi.fn()} />);
    expect(screen.getByText('Yes')).toBeInTheDocument();
    rerender(<ScriptResultsModal isOpen onClose={vi.fn()} />);
    expect(screen.queryByText('Script Execution Results')).not.toBeInTheDocument();
  });
});
