import { useState, useCallback, useRef } from 'react';
import { protoFetch } from '../../../shared/api/apiFetch';
import { SignInFirst } from '../../../shared/signIn/SignInFirst';
import { isAbortError } from '../../../shared/utils/errors';
import { requestValueWithDeadline } from '../../../shared/asyncRequest';
import type { ModalState, InvestigationScript } from '../../../types';

/** The API owns a 60s script runtime; leave transport time to return its result. */
export const SCRIPT_EXECUTION_DEADLINE_MS = 65_000;

interface UseScriptExecutionReturn {
  modalState: ModalState;
  openScriptEditor: (script?: InvestigationScript, content?: string, mode?: 'create' | 'edit' | 'view') => void;
  closeScriptEditor: () => void;
  closeScriptResults: () => void;
  executeScript: (scriptId: string, scriptContent: string) => Promise<void>;
  saveScript: (script: InvestigationScript, content: string) => Promise<void>;
  executionOutcomeUnknown: boolean;
  acknowledgeExecutionOutcome: () => void;
}

export const useScriptExecution = (): UseScriptExecutionReturn => {
  const [modalState, setModalState] = useState<ModalState>({
    reportModal: {
      isOpen: false,
      loading: false
    },
    scriptEditor: {
      isOpen: false,
      mode: 'view'
    },
    scriptResults: {
      isOpen: false
    }
  });
  const [executionOutcomeUnknown, setExecutionOutcomeUnknown] = useState(false);
  const executionOutcomeUnknownRef = useRef(false);
  const openedContent = useRef<string | undefined>(undefined);

  const openScriptEditor = useCallback((script?: InvestigationScript, content?: string, mode: 'create' | 'edit' | 'view' = 'view') => {
    openedContent.current = content;
    setModalState(prev => ({
      ...prev,
      scriptEditor: {
        isOpen: true,
        script,
        scriptContent: content,
        scriptId: script?.id,
        mode
      }
    }));
  }, []);

  const closeScriptEditor = useCallback(() => {
    setModalState(prev => ({
      ...prev,
      scriptEditor: {
        ...prev.scriptEditor,
        isOpen: false
      }
    }));
  }, []);

  const closeScriptResults = useCallback(() => {
    setModalState(prev => ({
      ...prev,
      scriptResults: {
        ...prev.scriptResults,
        isOpen: false
      }
    }));
  }, []);

  const executeScript = useCallback(async (scriptId: string, scriptContent: string) => {
    if (executionOutcomeUnknownRef.current) return;
    const [{ timestampFromDate }, { create }, { ScriptExecutionSchema, ScriptExecutionStatus }] = await Promise.all([
      import('@bufbuild/protobuf/wkt'),
      import('@bufbuild/protobuf'),
      import('@vrooli/proto-types/system-monitor/v1/scripts/scripts_pb'),
    ]);
    const startedAt = timestampFromDate(new Date());
    const executionId = `exec-${Date.now().toString()}`;
    const pendingExecution = create(ScriptExecutionSchema, {
      scriptId,
      executionId,
      status: ScriptExecutionStatus.RUNNING,
      startedAt,
    });

    setModalState(prev => ({
      ...prev,
      scriptResults: {
        isOpen: true,
        scriptId,
        executionId: pendingExecution.executionId,
        execution: pendingExecution
      },
      scriptEditor: {
        ...prev.scriptEditor,
        isOpen: false
      }
    }));

    // Only a changed text goes along: a text of one's own may ask for more
    // rights than running a script that is already there.
    const changed = scriptContent && scriptContent !== openedContent.current;
    const requestBody = changed ? JSON.stringify({ content: scriptContent }) : '{}';

    try {
      const { parseExecuteScriptResponse } = await import('../../../shared/api/proto-contracts/scripts');
      const data = await requestValueWithDeadline(new AbortController(), signal => protoFetch(
        `/investigations/scripts/${encodeURIComponent(scriptId)}/execute`,
        parseExecuteScriptResponse,
        {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: requestBody,
          signal,
        },
      ), SCRIPT_EXECUTION_DEADLINE_MS);

      if (data.execution) {
        executionOutcomeUnknownRef.current = false;
        setExecutionOutcomeUnknown(false);
        setModalState(prev => ({
          ...prev,
          scriptResults: {
            ...prev.scriptResults,
            execution: data.execution,
          }
        }));
      } else {
        throw new Error('The service returned no execution result.');
      }
    } catch (error) {
      if (error instanceof SignInFirst) {
        // It never ran, so the person is back where they can press Run again.
        setModalState(prev => ({
          ...prev,
          scriptResults: { ...prev.scriptResults, isOpen: false },
          scriptEditor: { ...prev.scriptEditor, ...(scriptContent ? { scriptContent } : {}), isOpen: true },
        }));
        return;
      }
      console.warn('Script execution outcome was not confirmed:', error);
      if (!isAbortError(error)) {
        executionOutcomeUnknownRef.current = true;
        setExecutionOutcomeUnknown(true);
        setModalState(prev => ({
          ...prev,
          scriptResults: {
            ...prev.scriptResults,
            execution: pendingExecution,
          },
        }));
        return;
      }
    }
  }, []);

  const acknowledgeExecutionOutcome = useCallback(() => {
    executionOutcomeUnknownRef.current = false;
    setExecutionOutcomeUnknown(false);
  }, []);

  const saveScript = useCallback(async (script: InvestigationScript, content: string): Promise<void> => {
    if (!script.id || !content.trim()) throw new Error('Script content is required');
    const { parseGetScriptResponse } = await import('../../../shared/api/proto-contracts/scripts');
    await requestValueWithDeadline(new AbortController(), signal => protoFetch(
      `/investigations/scripts/${encodeURIComponent(script.id)}`,
      parseGetScriptResponse,
      {
        method: 'PUT',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ id: script.id, content }),
        signal,
      },
    ));
    setModalState(prev => ({
      ...prev,
      scriptEditor: { ...prev.scriptEditor, isOpen: false }
    }));
  }, []);

  return {
    modalState,
    openScriptEditor,
    closeScriptEditor,
    closeScriptResults,
    executeScript,
    saveScript,
    executionOutcomeUnknown,
    acknowledgeExecutionOutcome,
  };
};
