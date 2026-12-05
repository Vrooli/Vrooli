/**
 * Dialogs used by ChatHeader - Rename, Delete confirmation, and Export.
 *
 * Extracted from ChatHeader.tsx for modularity.
 */
import { useState } from "react";
import { FileText, FileJson, File } from "lucide-react";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { OverlayActionBar } from "@vrooli/react-component-library/OverlayActionBar/1";
import { Input } from "@vrooli/react-component-library/Input/1.3.6";
import { exportChat, type ExportFormat } from "../../lib/api";

interface RenameDialogProps {
  open: boolean;
  onClose: () => void;
  chatName: string;
  onRename: (newName: string) => void;
}

export function RenameDialog({ open, onClose, chatName, onRename }: RenameDialogProps) {
  const [newName, setNewName] = useState(chatName);

  // Sync when opening
  if (open && newName !== chatName && !document.activeElement?.getAttribute("data-testid")?.includes("rename")) {
    // Will sync on next render
  }

  const handleRename = () => {
    if (newName.trim() && newName !== chatName) onRename(newName.trim());
    onClose();
  };

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={(next) => { if (!next) onClose(); }}
      title="Rename Chat"
      closeLabel="Close"
      dismissAffordance="close"
      size="md"
      testId="rename-chat-dialog"
      contentClassName="p-4"
      footer={<OverlayActionBar actions={[
        { id: "save", label: "Save", onSelect: handleRename, disabled: !newName.trim(), primary: true },
        { id: "cancel", label: "Cancel", onSelect: onClose },
      ]} />}
    >
        <Input
          value={newName}
          onChange={(e) => setNewName(e.target.value)}
          placeholder="Enter chat name..."
          autoFocus
          onKeyDown={(e) => { if (e.key === "Enter") handleRename(); }}
          data-testid="rename-chat-input"
        />
    </ResponsiveDialog>
  );
}

interface DeleteDialogProps {
  open: boolean;
  onClose: () => void;
  chatName: string;
  onDelete: () => void;
  confirmTestId?: string;
}

export function DeleteDialog({ open, onClose, chatName, onDelete, confirmTestId }: DeleteDialogProps) {
  const handleDelete = () => { onDelete(); onClose(); };

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={(next) => { if (!next) onClose(); }}
      title="Delete Chat"
      closeLabel="Close"
      dismissAffordance="close"
      size="md"
      testId="delete-chat-dialog"
      contentClassName="p-4"
      footer={<OverlayActionBar actions={[
        { id: "delete", label: "Delete", onSelect: handleDelete, testId: confirmTestId, primary: true },
        { id: "cancel", label: "Cancel", onSelect: onClose },
      ]} />}
    >
        <p className="text-slate-300">
          Are you sure you want to delete <strong>"{chatName}"</strong>? This action cannot be undone.
        </p>
    </ResponsiveDialog>
  );
}

interface ExportDialogProps {
  open: boolean;
  onClose: () => void;
  chatId: string;
  chatName: string;
}

export function ExportDialog({ open, onClose, chatId, chatName }: ExportDialogProps) {
  const [isExporting, setIsExporting] = useState(false);

  const handleExport = async (format: ExportFormat) => {
    try {
      setIsExporting(true);
      await exportChat(chatId, format);
      onClose();
    } catch (error) {
      console.error("Export failed:", error);
    } finally {
      setIsExporting(false);
    }
  };

  return (
    <ResponsiveDialog
      open={open}
      onOpenChange={(next) => { if (!next) onClose(); }}
      title="Export Chat"
      closeLabel="Close"
      dismissAffordance="close"
      size="md"
      testId="export-chat-dialog"
      contentClassName="p-4"
      footer={<OverlayActionBar actions={[{ id: "cancel", label: "Cancel", onSelect: onClose, primary: true }]} />}
    >
        <p className="text-slate-400 text-sm mb-4">Choose a format to export "{chatName}"</p>
        <div className="space-y-2">
          <button onClick={() => { void handleExport("markdown"); }} disabled={isExporting} className="w-full flex items-center gap-3 p-3 rounded-lg bg-white/5 hover:bg-white/10 transition-colors text-left" data-testid="export-markdown-button">
            <FileText className="h-5 w-5 text-indigo-400" />
            <div><div className="font-medium text-white">Markdown (.md)</div><div className="text-xs text-slate-500">Best for documentation and readability</div></div>
          </button>
          <button onClick={() => { void handleExport("json"); }} disabled={isExporting} className="w-full flex items-center gap-3 p-3 rounded-lg bg-white/5 hover:bg-white/10 transition-colors text-left" data-testid="export-json-button">
            <FileJson className="h-5 w-5 text-emerald-400" />
            <div><div className="font-medium text-white">JSON (.json)</div><div className="text-xs text-slate-500">Complete data with all metadata</div></div>
          </button>
          <button onClick={() => { void handleExport("txt"); }} disabled={isExporting} className="w-full flex items-center gap-3 p-3 rounded-lg bg-white/5 hover:bg-white/10 transition-colors text-left" data-testid="export-txt-button">
            <File className="h-5 w-5 text-slate-400" />
            <div><div className="font-medium text-white">Plain Text (.txt)</div><div className="text-xs text-slate-500">Simple format for any text editor</div></div>
          </button>
        </div>
    </ResponsiveDialog>
  );
}
