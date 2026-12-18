import { useCallback, useEffect, useRef, useState } from 'react';
import type { InvestigationScript } from '../../../types';
import { extractErrorMessage, protoFetch } from '../../../shared/api/apiFetch';
import { parseGetScriptResponse, parseListScriptsResponse } from '../../../shared/api/proto-contracts/scripts';
import { isAbortError } from '../../../shared/utils/errors';
import { REQUEST_DEADLINE_MS, requestWithDeadline } from '../../../shared/asyncRequest';

interface ScriptCatalogState {
  scripts: InvestigationScript[] | null;
  pending: boolean;
  inventoryError: string | null;
  openingScriptId: string | null;
  sourceError: { scriptId: string; message: string } | null;
  refresh: () => Promise<void>;
  open: (script: InvestigationScript, onOpen: (script: InvestigationScript, content: string, mode: 'view') => void) => Promise<unknown>;
}

async function requestScriptValue<T>(controller: AbortController, load: (signal: AbortSignal) => Promise<T>): Promise<T> {
  const result = await requestWithDeadline(controller, load);
  if (result.kind === 'value') return result.value;
  if (result.kind === 'timeout') throw new Error(`Request timed out after ${String(REQUEST_DEADLINE_MS / 1000)} seconds.`);
  const error = new Error('Request was cancelled.');
  error.name = 'AbortError';
  throw error;
}

/** One inventory/source request lifecycle shared by the route and compact panel. */
export function useScriptCatalog(): ScriptCatalogState {
  const [scripts, setScripts] = useState<InvestigationScript[] | null>(null);
  const [pending, setPending] = useState(true);
  const [inventoryError, setInventoryError] = useState<string | null>(null);
  const [openingScriptId, setOpeningScriptId] = useState<string | null>(null);
  const [sourceError, setSourceError] = useState<ScriptCatalogState['sourceError']>(null);
  const inventoryRequest = useRef<AbortController | null>(null);
  const sourceRequest = useRef<AbortController | null>(null);
  const inventoryVersion = useRef(0);
  const sourceVersion = useRef(0);

  const refresh = useCallback(async () => {
    const version = ++inventoryVersion.current;
    inventoryRequest.current?.abort();
    const controller = new AbortController();
    inventoryRequest.current = controller;
    setPending(true);
    setInventoryError(null);
    try {
      const response = await requestScriptValue(controller, signal => protoFetch(
        '/investigations/scripts', parseListScriptsResponse, { signal },
      ));
      if (version !== inventoryVersion.current) return;
      setScripts(response.scripts);
    } catch (error) {
      if (version === inventoryVersion.current && !isAbortError(error)) {
        setInventoryError(extractErrorMessage(error, 'Could not load scripts'));
      }
    } finally {
      if (version === inventoryVersion.current) {
        setPending(false);
        if (inventoryRequest.current === controller) inventoryRequest.current = null;
      }
    }
  }, []);

  const open = useCallback(async (
    script: InvestigationScript,
    onOpen: (script: InvestigationScript, content: string, mode: 'view') => void,
  ): Promise<unknown> => {
    const version = ++sourceVersion.current;
    sourceRequest.current?.abort();
    const controller = new AbortController();
    sourceRequest.current = controller;
    setOpeningScriptId(script.id);
    setSourceError(null);
    try {
      const response = await requestScriptValue(controller, signal => protoFetch(
        `/investigations/scripts/${encodeURIComponent(script.id)}`,
        parseGetScriptResponse,
        { signal },
      ));
      if (version !== sourceVersion.current) return null;
      onOpen(response.script ?? script, response.content, 'view');
      return undefined;
    } catch (error) {
      if (version !== sourceVersion.current || isAbortError(error)) return undefined;
      setSourceError({ scriptId: script.id, message: extractErrorMessage(error, 'Could not load script source') });
      return error;
    } finally {
      if (version === sourceVersion.current) {
        setOpeningScriptId(null);
        if (sourceRequest.current === controller) sourceRequest.current = null;
      }
    }
  }, []);

  useEffect(() => {
    void refresh();
    return () => {
      inventoryVersion.current += 1;
      sourceVersion.current += 1;
      inventoryRequest.current?.abort();
      sourceRequest.current?.abort();
    };
  }, [refresh]);

  return { scripts, pending, inventoryError, openingScriptId, sourceError, refresh, open };
}

export function filterScripts(scripts: readonly InvestigationScript[], query: string): readonly InvestigationScript[] {
  const term = query.trim().toLowerCase();
  if (!term) return scripts;
  return scripts.filter(script => [script.name, script.description, script.category, script.id]
    .some(value => value.toLowerCase().includes(term)));
}
