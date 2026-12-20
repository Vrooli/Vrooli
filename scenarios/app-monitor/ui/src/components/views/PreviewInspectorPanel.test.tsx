import { createRef } from 'react';
import { render, screen } from '@testing-library/react';
import { describe, expect, it, vi } from 'vitest';
import PreviewInspectorPanel from './PreviewInspectorPanel';
import type { PreviewInspectorState } from './usePreviewInspector';

describe('PreviewInspectorPanel position styles', () => {
  it('keeps rounded drag coordinates in owner CSS variables', () => {
    const noop = vi.fn();
    const inspector = {
      shouldRenderInspectorDialog: true,
      inspectorDialogRef: createRef<HTMLDivElement>(),
      inspectorDialogPosition: { x: 40.6, y: 72.2 },
      isInspectorDragging: false,
      inspectorDialogTitleId: 'inspector-title',
      inspectorDetailsSectionId: 'details',
      inspectorDetailsContentId: 'details-content',
      inspectorScreenshotSectionId: 'screenshot',
      inspectorScreenshotContentId: 'screenshot-content',
      inspectorReportNoteId: 'report-note',
      inspectorDetailsExpanded: false,
      toggleInspectorDetails: noop,
      inspectStatusMessage: null,
      inspectCopyFeedback: null,
      inspectTarget: null,
      inspectActiveChipLabel: null,
      inspectMeta: null,
      inspectRect: null,
      inspectSizeLabel: null,
      inspectPositionLabel: null,
      inspectClassTokens: [],
      inspectSelectorValue: null,
      inspectLabelValue: null,
      inspectTextValue: null,
      inspectTextPreview: null,
      inspectAriaDescription: null,
      inspectTitleValue: null,
      inspectMethodLabel: null,
      inspectAncestors: [],
      inspectAncestorIndex: 0,
      inspectAncestorCanStepParent: false,
      inspectAncestorCanStepChild: false,
      handleInspectorAncestorStep: noop,
      handleInspectorAncestorSelect: noop,
      inspectorScreenshot: null,
      isInspectorScreenshotCapturing: false,
      inspectorScreenshotExpanded: false,
      toggleInspectorScreenshotExpanded: noop,
      inspectorCaptureNote: '',
      handleInspectorCaptureNoteChange: noop,
      handleAddInspectorCaptureToReport: noop,
      inspectorReportStatus: null,
      handleInspectorViewReport: noop,
      handleInspectorInspectAnother: noop,
      handleCopySelector: noop,
      handleCopyText: noop,
      handleDownloadInspectorScreenshot: noop,
      handleToggleInspectMode: noop,
      handleInspectorDialogClose: noop,
      handleInspectorPointerDown: noop,
      handleInspectorPointerMove: noop,
      handleInspectorPointerUp: noop,
      handleInspectorClickCapture: noop,
    } as unknown as PreviewInspectorState;

    const { container } = render(
      <PreviewInspectorPanel
        inspectState={{ active: false, supported: true } as never}
        previewUrl="/preview"
        inspector={inspector}
      />,
    );
    const dialog = screen.getByRole('dialog', { name: 'Element inspector' });

    expect(container.contains(dialog)).toBe(true);
    expect(dialog.getAttribute('style')).toContain('--inspector-x: 41px');
    expect(dialog.getAttribute('style')).toContain('--inspector-y: 72px');
  });
});
