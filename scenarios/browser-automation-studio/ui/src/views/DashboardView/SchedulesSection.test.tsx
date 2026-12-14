import { beforeEach, describe, expect, it, vi } from 'vitest';
import { fireEvent, render, screen, waitFor } from '@/test-utils';
import { useScheduleStore } from '@stores/scheduleStore';
import { useWorkflowStore } from '@stores/workflowStore';
import SchedulesTab from './SchedulesSection';

describe('SchedulesTab delete confirmation', () => {
  const deleteSchedule = vi.fn().mockResolvedValue(true);

  beforeEach(() => {
    deleteSchedule.mockClear();
    useScheduleStore.setState({
      schedules: [{
        id: 'schedule-1',
        workflow_id: 'workflow-1',
        name: 'Daily check',
        cron_expression: '0 9 * * *',
        timezone: 'UTC',
        is_active: true,
      }],
      isLoading: false,
      error: null,
      fetchSchedules: vi.fn(),
      createSchedule: vi.fn(),
      updateSchedule: vi.fn(),
      deleteSchedule,
      toggleSchedule: vi.fn(),
      triggerSchedule: vi.fn(),
      clearError: vi.fn(),
    });
    useWorkflowStore.setState({ workflows: [], loadWorkflows: vi.fn() });
  });

  it('cancels without deletion and confirms the selected schedule', async () => {
    render(<SchedulesTab />);

    fireEvent.click(screen.getByTitle('Delete schedule'));
    const dialog = await screen.findByRole('alertdialog', { name: /delete schedule/i });
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument());
    expect(deleteSchedule).not.toHaveBeenCalled();

    fireEvent.click(screen.getByTitle('Delete schedule'));
    fireEvent.click(await screen.findByRole('button', { name: 'Delete' }));
    await waitFor(() => expect(deleteSchedule).toHaveBeenCalledWith('schedule-1'));
    expect(dialog).not.toBeInTheDocument();
  });
});
