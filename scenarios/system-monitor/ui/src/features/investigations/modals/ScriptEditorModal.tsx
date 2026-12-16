import { useState, useEffect } from 'react';
import { Select } from '@vrooli/react-component-library/Select/2';
import { Input as RclInput } from '@vrooli/react-component-library/Input/1';
import { Textarea as RclTextarea } from '@vrooli/react-component-library/Textarea/1';
import { Play, Save, Eye, Edit, Loader } from 'lucide-react';
import { ScriptHighlighter } from '../../../shared/components/LazyScriptHighlighter';
import { DialogBody, DialogContent, DialogHeader, DialogRoot, DialogTitle } from '@vrooli/react-component-library/Dialog/1';
import type { InvestigationScript } from '../../../types';
import { timestampFromDate } from '@bufbuild/protobuf/wkt';
import { create } from '@bufbuild/protobuf';
import { InvestigationScriptSchema } from '@vrooli/proto-types/system-monitor/v1/scripts/scripts_pb';
import { ActionButton } from '../../../shared/components/ActionButton';
import { Button as RclButton } from '@vrooli/react-component-library/Button/2';
import { extractErrorMessage } from '../../../shared/api/apiFetch';
import { useRemoteReadOnly } from '../../machines/subjectContext';
import './ScriptModal.css';

const makeScriptData = (script?: InvestigationScript): InvestigationScript => create(InvestigationScriptSchema, {
  id: script?.id ?? '',
  name: script?.name ?? '',
  description: script?.description ?? '',
  category: script?.category ?? 'performance',
  createdAt: script?.createdAt ?? timestampFromDate(new Date()),
  updatedAt: script?.updatedAt ?? timestampFromDate(new Date()),
  author: script?.author ?? 'user',
  enabled: script?.enabled ?? true,
});


interface ScriptEditorModalProps {
  isOpen: boolean;
  script?: InvestigationScript;
  scriptContent?: string;
  mode: 'create' | 'edit' | 'view';
  onClose: () => void;
  onExecute: (scriptId: string, content: string) => Promise<void>;
  onSave?: (script: InvestigationScript, content: string) => Promise<void>;
}

export const ScriptEditorModal = ({
  isOpen,
  script,
  scriptContent: initialContent,
  mode,
  onClose,
  onExecute,
  onSave
}: ScriptEditorModalProps) => {
  const readOnly = useRemoteReadOnly();
  const [currentMode, setCurrentMode] = useState<'view' | 'edit'>(mode === 'create' ? 'edit' : 'view');
  const [scriptContent, setScriptContent] = useState(initialContent || '');
  const [isExecuting, setIsExecuting] = useState(false);
  const [isSaving, setIsSaving] = useState(false);
  const [saveError, setSaveError] = useState<string | null>(null);
  const [scriptData, setScriptData] = useState<InvestigationScript>(() => makeScriptData(script));

  useEffect(() => {
    if (!isOpen) return;
    setCurrentMode(mode === 'create' ? 'edit' : 'view');
    setScriptData(makeScriptData(script));
    setScriptContent(initialContent ?? '');
  }, [initialContent, isOpen, mode, script]);

  const handleExecute = async () => {
    if (!script?.id || !scriptContent) return;

    setIsExecuting(true);
    try {
      await onExecute(script.id, scriptContent);
    } catch (error) {
      console.error('Failed to execute script:', error);
    } finally {
      setIsExecuting(false);
    }
  };

  const handleSave = async () => {
    if (!onSave) return;

    setIsSaving(true);
    setSaveError(null);
    try {
      await onSave(scriptData, scriptContent);
    } catch (error) {
      setSaveError(`Save not confirmed: ${extractErrorMessage(error, 'The request failed.')}.`);
    } finally {
      setIsSaving(false);
    }
  };

  const toggleMode = () => {
    setCurrentMode(currentMode === 'view' ? 'edit' : 'view');
  };

  return (
    <DialogRoot open={isOpen} onOpenChange={open => { if (!open) onClose(); }} fullScreenMobile contentClassName="system-monitor-modal system-monitor-modal--lg">
      <DialogContent>
      <DialogTitle className="rcl-visually-hidden">Script editor</DialogTitle>
      <DialogHeader onClose={onClose}>
        <div className="icon-text gap-md">
          <div className="script-editor__identity">
            <h3 className="script-modal__title">
              {script?.name || 'New Investigation Script'}
            </h3>
            <p className="m-0 text-dim-sm">
              {script?.description || 'Enter script description...'}
            </p>
          </div>

          <div className="icon-text">
            {mode !== 'create' && (
              <ActionButton

                onClick={toggleMode}
                disabled={readOnly}
                title={currentMode === 'view' ? 'Edit Script' : 'View Script'}
              >
                {currentMode === 'view' ? <Edit size={16} /> : <Eye size={16} />}
                {currentMode === 'view' ? 'EDIT' : 'VIEW'}
              </ActionButton>
            )}

            {scriptContent && (
              <RclButton

                onClick={() => { void handleExecute(); }}
                disabled={readOnly || isExecuting}
                title={readOnly ? 'Read-only access: script execution is disabled for this machine' : 'Execute Script'} variant="primary" size="sm" shape="square"
              >
                {isExecuting ? <Loader size={16} className="animate-spin" /> : <Play size={16} />}
                {isExecuting ? 'RUNNING...' : 'RUN'}
              </RclButton>
            )}

            {(currentMode === 'edit' || mode === 'create') && onSave && (
              <ActionButton
                variant="primary"
                onClick={() => { void handleSave(); }}
                disabled={readOnly || isSaving}
                title={readOnly ? 'Read-only access: script edits are disabled for this machine' : 'Save Script'}
              >
                {isSaving ? <Loader size={16} className="animate-spin" /> : <Save size={16} />}
                {isSaving ? 'SAVING...' : 'SAVE'}
              </ActionButton>
            )}
          </div>
        </div>
      </DialogHeader>

      <DialogBody className="modal-body__fill">

        {saveError && <p className="script-editor__save-error" role="alert">{saveError} Retry to confirm.</p>}

        {/* Script Metadata (when editing) */}
        {(currentMode === 'edit' || mode === 'create') && (
          <div className="script-metadata script-editor__metadata">
            <div className="script-editor__fields">
              <div>
                <label className="input-label" htmlFor="script-id">Script ID</label>
                <RclInput
                  id="script-id"
                  type="text"
                  value={scriptData.id}
                  onChange={(e) => { setScriptData({...scriptData, id: e.target.value}); }}
                  placeholder="script-name"
                />
              </div>

              <div>
                <label className="input-label" htmlFor="script-name">Name</label>
                <RclInput
                  id="script-name"
                  type="text"
                  value={scriptData.name}
                  onChange={(e) => { setScriptData({...scriptData, name: e.target.value}); }}
                  placeholder="Human readable name"
                />
              </div>

              <div>
                <label className="input-label" htmlFor="script-category">Category:</label>
                <Select
                  id="script-category"
                  value={scriptData.category}
                  onValueChange={(category) => { setScriptData({...scriptData, category}); }}
                  options={[
                    { value: 'performance', label: 'Performance' },
                    { value: 'process-analysis', label: 'Process Analysis' },
                    { value: 'resource-management', label: 'Resource Management' },
                    { value: 'network', label: 'Network' },
                    { value: 'storage', label: 'Storage' },
                  ]}
                />
              </div>
            </div>

            <div className="mt-md">
              <label className="input-label" htmlFor="script-description">Description</label>
              <RclTextarea
                id="script-description"
                className="script-editor__description"
                value={scriptData.description}
                onChange={(e) => { setScriptData({...scriptData, description: e.target.value}); }}
                placeholder="Brief description of what this script investigates"
                rows={2}
              />
            </div>
          </div>
        )}

        {/* Code Editor/Viewer */}
        <div className="code-section flex-1 flex-col overflow-hidden">
          <div className="code-header script-editor__code-header">
            <span id="script-code-label">Script Code</span>
            <div className="text-secondary">
              {currentMode === 'view' ? 'Read Only' : 'Editable'} | {scriptContent.length} chars
            </div>
          </div>

          <div className="script-editor__code-content">
            {currentMode === 'view' ? (
              <ScriptHighlighter content={scriptContent || '# No script content available'} />
            ) : (
              <RclTextarea
                aria-labelledby="script-code-label"
                value={scriptContent}
                onChange={(e) => { setScriptContent(e.target.value); }}
                placeholder="#!/bin/bash&#10;# Your investigation script here..."
                className="script-editor__source"
              />
            )}
          </div>
        </div>
      </DialogBody>
      </DialogContent>
    </DialogRoot>
  );
};
