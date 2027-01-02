import { act, fireEvent, screen, waitFor } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';

import { renderWithProviders as render } from '../../test-utils/index.js';
import { previewModel } from '../../test-utils/previewFixtures.js';
import { NO_CAPABILITIES, type PreviewListing, type PreviewSource } from '../../source/types.js';
import { useFilePreviewController } from '../../viewer/useFilePreviewController.js';
import { FileViewer } from '../../viewer/FileViewer.js';
import { PathPill } from '../../viewer/ViewerLocation.js';

// A source with folders and host parent folders, whose operations are spies so
// each test scripts the outcome of one call. The spies keep the session first.
const resolveFilePreview = vi.fn();
const listDirectory = vi.fn();
const getFilePreviewText = vi.fn();
const source: PreviewSource = {
  scope: 'session',
  capabilities: { ...NO_CAPABILITIES, parentFolders: true },
  resolve: async (path) => ({ outcome: 'resolved', model: await resolveFilePreview('session', path) }),
  readText: (model) => getFilePreviewText('session', model.previewId),
  listDirectory: (model, options) => listDirectory('session', model.previewId, options) as Promise<PreviewListing>,
};

function Harness({ close }: { close: () => void }) {
  const controller = useFilePreviewController(source);
  return <>
    <button onClick={() => { void controller.openPreview('/root'); }}>Open folder</button>
    <button onClick={() => { void controller.openPreview('/root/child.txt'); }}>Open file</button>
    <FileViewer source={source} controller={controller} onClose={close} />
  </>;
}
function setup() {
  resolveFilePreview.mockImplementation((_session, path) => Promise.resolve(previewModel({ previewId: path, kind: path.endsWith('.txt') ? 'text' : 'directory', resolvedPath: path, basename: path.split('/').at(-1) ?? '', listingAvailable: !path.endsWith('.txt'), textContentAvailable: path.endsWith('.txt') })));
  listDirectory.mockImplementation((_session, path) => Promise.resolve({ resolvedPath: path, parentPath: '/', entries: [{ name: 'child.txt', kind: 'text', entryType: 'file', canPreview: true, sizeBytes: 10, mtimeMs: 0, symlinkTarget: '', symlinkBroken: false, mode: '', childCount: null }], totalEntries: 1, truncated: false, nextPageToken: '', effectiveSort: 'dirs_first_name', sort: 'dirs_first_name', showHidden: false, warnings: [] }));
  getFilePreviewText.mockResolvedValue({ resolvedPath: '/root/child.txt', kind: 'text', mimeType: 'text/plain', content: 'Hello', truncated: false });
  const close = vi.fn(); render(<Harness close={close} />); return close;
}
beforeEach(() => { Object.defineProperty(HTMLElement.prototype, 'scrollIntoView', { configurable: true, value: vi.fn() }); });
describe('folder navigation within the drawer', () => {
  it('keeps one stable Back target when returning from a file to the root, without dismissing', async () => {
    const close = setup(); fireEvent.click(screen.getByText('Open folder'));
    await screen.findByTestId('file-preview-directory');
    const back = screen.getByTestId('file-preview-back'); expect(back).toBeDisabled();
    fireEvent.click(screen.getByTestId('directory-entry')); await screen.findByTestId('file-preview-code');
    expect(screen.getByTestId('file-preview-back')).toBe(back); expect(back).toBeEnabled();
    fireEvent.click(back); await screen.findByTestId('file-preview-directory');
    expect(screen.getByTestId('file-preview-back')).toBe(back); expect(back).toBeDisabled();
    await waitFor(() => { expect(screen.getByTestId('file-preview-navigation')).toHaveFocus(); });
    fireEvent.click(back); expect(close).not.toHaveBeenCalled();
    expect(screen.getByTestId('messages-file-viewer-panel')).toHaveAttribute('data-state', 'open');
  });
  it('steps between sibling files with the arrow controls', async () => {
    setup();
    const first = { name: 'child.txt', kind: 'text', entryType: 'file', canPreview: true, sizeBytes: 10, mtimeMs: 0, symlinkTarget: '', symlinkBroken: false, mode: '', childCount: null };
    const second = { ...first, name: 'second.txt' };
    listDirectory.mockImplementationOnce(() => Promise.resolve({
      resolvedPath: '/root', parentPath: '/', entries: [first, second], totalEntries: 2, truncated: false,
      nextPageToken: '', effectiveSort: 'dirs_first_name', sort: 'dirs_first_name', showHidden: false, warnings: [],
    }));
    fireEvent.click(screen.getByText('Open folder'));
    await screen.findByTestId('file-preview-directory');
    fireEvent.click(screen.getAllByTestId('directory-entry')[0]!);
    await screen.findByTestId('file-preview-code');

    expect(screen.getByTestId('file-preview-previous')).toBeDisabled();
    expect(screen.getByTestId('file-preview-next')).toBeEnabled();
    fireEvent.click(screen.getByTestId('file-preview-next'));
    await waitFor(() => { expect(screen.getByTestId('file-preview-next')).toBeDisabled(); });
    expect(screen.getByTestId('file-preview-previous')).toBeEnabled();
    fireEvent.click(screen.getByTestId('file-preview-previous'));
    await waitFor(() => { expect(screen.getByTestId('file-preview-previous')).toBeDisabled(); });
  });
  it('keeps the current folder mounted while the next folder loads', async () => {
    const close = setup();
    const child = { name: 'child.txt', kind: 'text', entryType: 'file', canPreview: true, sizeBytes: 10, mtimeMs: 0, symlinkTarget: '', symlinkBroken: false, mode: '', childCount: null };
    const sub = { name: 'sub', kind: 'directory', entryType: 'directory', canPreview: true, sizeBytes: 0, mtimeMs: 0, symlinkTarget: '', symlinkBroken: false, mode: '', childCount: 0 };
    listDirectory.mockImplementationOnce(() => Promise.resolve({
      resolvedPath: '/root', parentPath: '/', entries: [child, sub], totalEntries: 2, truncated: false,
      nextPageToken: '', effectiveSort: 'dirs_first_name', sort: 'dirs_first_name', showHidden: false, warnings: [],
    }));
    fireEvent.click(screen.getByText('Open folder'));
    await screen.findByTestId('file-preview-directory');
    const stable = screen.getByTestId('file-preview-directory');

    let finish: ((value: PreviewListing) => void) | undefined;
    listDirectory.mockImplementationOnce(() => new Promise((resolve) => { finish = resolve; }));
    fireEvent.click(screen.getAllByTestId('directory-entry')[1]!);

    // The old folder and its measured layout stay on screen while the new one
    // resolves, so the pane never collapses to a spinner.
    await waitFor(() => { expect(screen.getByTestId('file-preview-progress')).toBeInTheDocument(); });
    expect(screen.getByTestId('file-preview-directory')).toBe(stable);
    await waitFor(() => { expect(finish).toBeDefined(); });
    await act(async () => {
      finish?.({ resolvedPath: '/root/sub', parentPath: '/root', entries: [], totalEntries: 0, truncated: false, nextPageToken: '', effectiveSort: 'dirs_first_name', sort: 'dirs_first_name', showHidden: false, warnings: [] });
      await Promise.resolve();
    });
    await waitFor(() => { expect(screen.queryByTestId('file-preview-progress')).not.toBeInTheDocument(); });
    expect(screen.getByTestId('file-preview-directory')).toBe(stable);
    expect(close).not.toHaveBeenCalled();
  });

  it('opens the containing folder from a file opened directly, and Back returns to the file', async () => {
    const close = setup(); fireEvent.click(screen.getByText('Open file'));
    await screen.findByTestId('file-preview-code');
    // No navigation history yet, but the file still offers a way into its folder
    // from the unified path pill.
    expect(screen.queryByTestId('file-preview-navigation')).not.toBeInTheDocument();
    fireEvent.click(screen.getByTestId('file-preview-path-search-toggle'));
    fireEvent.click(screen.getByTestId('file-preview-open-folder'));
    await screen.findByTestId('file-preview-directory');
    expect(listDirectory).toHaveBeenCalledWith('session', '/root', expect.anything());
    const back = screen.getByTestId('file-preview-back'); expect(back).toBeEnabled();
    fireEvent.click(back); await screen.findByTestId('file-preview-code');
    expect(close).not.toHaveBeenCalled();
  });
  it('returns from a failed child load and ignores the dismissed request response', async () => {
    const close = setup(); fireEvent.click(screen.getByText('Open folder')); await screen.findByTestId('file-preview-directory');
    let complete: ((value: ReturnType<typeof previewModel>) => void) | undefined;
    resolveFilePreview.mockImplementationOnce(() => new Promise(resolve => { complete = resolve; }));
    fireEvent.click(screen.getByTestId('directory-entry')); fireEvent.click(screen.getByTestId('file-preview-back'));
    await screen.findByTestId('file-preview-directory');
    await act(async () => { complete?.(previewModel({ kind: 'image' })); await Promise.resolve(); });
    expect(screen.getByTestId('file-preview-directory')).toBeInTheDocument(); expect(close).not.toHaveBeenCalled();
    resolveFilePreview.mockRejectedValueOnce(new Error('Missing file'));
    fireEvent.click(screen.getByTestId('directory-entry')); await screen.findByText('Missing file');
    fireEvent.click(screen.getByTestId('file-preview-back')); await screen.findByTestId('file-preview-directory'); expect(close).not.toHaveBeenCalled();
  });
  it('navigates from the unified path pill with matching entries, typed paths, and history', async () => {
    setup();
    fireEvent.click(screen.getByText('Open folder'));
    await screen.findByTestId('file-preview-directory');
    const pill = screen.getByTestId('file-preview-location-pill');
    expect(screen.queryByTestId('directory-up')).not.toBeInTheDocument();
    expect(pill).toContainElement(screen.getByTestId('file-preview-breadcrumbs'));

    fireEvent.click(screen.getByTestId('file-preview-path-search-toggle'));
    const input = screen.getByTestId('file-preview-path-input');
    expect(pill).toContainElement(input);
    fireEvent.change(input, { target: { value: 'child' } });
    const match = await screen.findByTestId('file-preview-path-match');
    expect(match).toHaveTextContent('child.txt');
    fireEvent.click(match);
    await screen.findByTestId('file-preview-code');

    fireEvent.click(screen.getByTestId('file-preview-path-search-toggle'));
    const typed = screen.getByTestId('file-preview-path-input');
    fireEvent.change(typed, { target: { value: '/root/child.txt' } });
    fireEvent.keyDown(typed, { key: 'Enter' });
    await waitFor(() => { expect(getFilePreviewText).toHaveBeenCalled(); });
    expect(await screen.findByTestId('file-preview-code')).toHaveTextContent('Hello');
  });

  it('offers recent files and stack history in the path pill dropdown', async () => {
    const onNavigate = vi.fn();
    const onSelect = vi.fn();
    render(<PathPill
      path="/root"
      directory
      crumbs={[{ label: '/', path: '/' }, { label: 'root', path: '/root' }]}
      recentFiles={[{ id: 'recent-1', path: '/root/report.md', name: 'report.md', meta: '/root', onSelect }]}
      history={[{ path: '/root/sub', label: 'sub', isDirectory: true }]}
      parentPath="/"
      onNavigate={onNavigate}
    />);
    fireEvent.click(screen.getByTestId('file-preview-path-search-toggle'));
    const history = screen.getAllByTestId('file-preview-path-history');
    expect(history[0]).toHaveTextContent('report.md');
    expect(history[1]).toHaveTextContent('sub');
    fireEvent.click(history[0]!);
    expect(onSelect).toHaveBeenCalledTimes(1);

    fireEvent.click(screen.getByTestId('file-preview-path-search-toggle'));
    fireEvent.click(screen.getByTestId('file-preview-path-parent'));
    expect(onNavigate).toHaveBeenCalledWith('/');
  });

  it('keeps the folder toolbar mounted and preserves focus during a sort refresh', async () => {
    const close = setup(); fireEvent.click(screen.getByText('Open folder')); await screen.findByTestId('file-preview-directory');
    const original = await listDirectory('session', '/root', { sort: 'dirs_first_name', showHidden: false });
    let finish: ((value: typeof original) => void) | undefined;
    listDirectory.mockImplementationOnce(() => new Promise(resolve => { finish = resolve; }));
    const sort = screen.getByTestId('directory-sort'); sort.focus();
    fireEvent.change(sort, { target: { value: 'name' } });
    expect(sort).toHaveFocus();
    expect(screen.getByTestId('directory-toolbar')).toBeInTheDocument();
    expect(screen.getByTestId('directory-toggle-hidden')).toHaveAttribute('aria-disabled', 'true');
    await act(async () => { finish?.({ ...original, sort: 'name', effectiveSort: 'name' }); await Promise.resolve(); });
    expect(screen.getByTestId('directory-toolbar')).toBeInTheDocument();
    expect(screen.getByTestId('directory-sort')).toHaveValue('name');
    expect(close).not.toHaveBeenCalled();
  });
});
