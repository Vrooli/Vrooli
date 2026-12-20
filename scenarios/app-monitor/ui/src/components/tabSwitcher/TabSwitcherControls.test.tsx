import { createRef } from 'react';
import { fireEvent, render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import { TabSwitcherControls } from './TabSwitcherControls';

describe('tab switcher segments', () => {
  it('keeps selection and roving keyboard navigation in the shared Tabs asset', () => {
    const onSegmentSelect = vi.fn();
    render(
      <TabSwitcherControls
        activeSegment="apps"
        onSegmentSelect={onSegmentSelect}
        search=""
        onSearchChange={vi.fn()}
        onSearchClear={vi.fn()}
        onSearchEnter={vi.fn()}
        searchInputRef={createRef<HTMLInputElement>()}
      />,
    );

    const scenarios = screen.getByRole('tab', { name: 'Scenarios' });
    const resources = screen.getByRole('tab', { name: 'Resources' });
    expect(scenarios).toHaveAttribute('aria-selected', 'true');
    expect(resources).toHaveAttribute('aria-selected', 'false');

    fireEvent.keyDown(scenarios, { key: 'ArrowRight' });
    expect(onSegmentSelect).toHaveBeenCalledWith('resources');
    expect(resources).toHaveFocus();
  });
});
