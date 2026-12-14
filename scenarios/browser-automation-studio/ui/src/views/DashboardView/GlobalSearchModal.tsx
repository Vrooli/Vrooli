import React, { useState, useEffect, useRef, useCallback } from 'react';
import { fetchProjectsList } from '@/domains/projects/services/projectApi';
import { ResponsiveDialog } from '@vrooli/react-component-library/ResponsiveDialog/1';

interface SearchResult {
  id: string;
  name: string;
  type: 'workflow' | 'project' | 'execution';
  projectId?: string;
  projectName?: string;
  workflowId?: string;
  status?: string;
  updatedAt?: Date;
}

interface GlobalSearchModalProps {
  isOpen: boolean;
  onClose: () => void;
  onSelectWorkflow: (projectId: string, workflowId: string) => void;
  onSelectProject: (projectId: string) => void;
  onSelectExecution: (executionId: string, workflowId: string) => void;
  onRunWorkflow: (workflowId: string) => void;
}

const isRecord = (value: unknown): value is Record<string, unknown> =>
  typeof value === 'object' && value !== null;

const pickString = (record: Record<string, unknown>, key: string): string | undefined => {
  const value = record[key];
  return typeof value === 'string' ? value : undefined;
};

const getRecordsArray = (value: unknown, key: string): Record<string, unknown>[] => {
  if (!isRecord(value)) {
    return [];
  }
  const raw = value[key];
  if (!Array.isArray(raw)) {
    return [];
  }
  return raw.filter(isRecord);
};

export const GlobalSearchModal: React.FC<GlobalSearchModalProps> = ({
  isOpen,
  onClose,
  onSelectWorkflow,
  onSelectProject,
  onSelectExecution,
  onRunWorkflow,
}) => {
  const [query, setQuery] = useState('');
  const [results, setResults] = useState<SearchResult[]>([]);
  const [selectedIndex, setSelectedIndex] = useState(0);
  const [isLoading, setIsLoading] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);
  const resultsRef = useRef<HTMLDivElement>(null);

  // Focus input when modal opens
  useEffect(() => {
    if (isOpen) {
      setQuery('');
      setResults([]);
      setSelectedIndex(0);
    }
  }, [isOpen]);

  // Search function
  const search = useCallback(async (searchQuery: string) => {
    if (!searchQuery.trim()) {
      setResults([]);
      return;
    }

    setIsLoading(true);
    try {
      const searchLower = searchQuery.toLowerCase();

      const { fetchWorkflowList } = await import('@/domains/workflows/services/workflowApi');
      const { fetchExecutionsList } = await import('@/domains/executions/services/executionApi');

      // Fetch all data in parallel
      const [projects, workflowItems, executionsItems] = await Promise.all([
        fetchProjectsList(),
        fetchWorkflowList(50),
        fetchExecutionsList(20),
      ]);

      const workflowsData = { workflows: workflowItems };
      const executionsData: unknown = { executions: executionsItems };

      const projectsMap = new Map<string, string>();
      const searchResults: SearchResult[] = [];

      projects.forEach((p) => {
        projectsMap.set(p.id, p.name);
        if (p.name.toLowerCase().includes(searchLower) || (p.description ?? '').toLowerCase().includes(searchLower)) {
          searchResults.push({
            id: p.id,
            name: p.name,
            type: 'project',
          });
        }
      });

      // Process workflows
      const workflows = getRecordsArray(workflowsData, 'workflows');
      workflows.forEach((workflow) => {
        const id = pickString(workflow, 'id');
        const name = pickString(workflow, 'name');
        if (!id || !name) return;
        const projectId = pickString(workflow, 'project_id') ?? pickString(workflow, 'projectId') ?? '';
        const updatedAtValue =
          pickString(workflow, 'updated_at') ?? pickString(workflow, 'updatedAt') ?? new Date().toISOString();
        if (name.toLowerCase().includes(searchLower)) {
          searchResults.push({
            id,
            name,
            type: 'workflow',
            projectId,
            projectName: projectsMap.get(projectId) ?? 'Unknown',
            updatedAt: new Date(updatedAtValue),
          });
        }
      });

      // Build workflow names map for executions
      const workflowNames = new Map<string, { name: string; projectId?: string; projectName?: string }>();
      workflows.forEach((workflow) => {
        const id = pickString(workflow, 'id');
        const name = pickString(workflow, 'name');
        if (!id || !name) return;
        const projectId = pickString(workflow, 'project_id') ?? pickString(workflow, 'projectId') ?? '';
        workflowNames.set(id, {
          name,
          projectId,
          projectName: projectsMap.get(projectId),
        });
      });

      // Process executions (only if query matches workflow name)
      const executions = getRecordsArray(executionsData, 'executions');
      executions.forEach((execution) => {
        const id = pickString(execution, 'id');
        const workflowId = pickString(execution, 'workflow_id') ?? pickString(execution, 'workflowId') ?? '';
        const status = pickString(execution, 'status') ?? '';
        if (!id || !workflowId) return;
        const workflowInfo = workflowNames.get(workflowId);
        if (workflowInfo && workflowInfo.name.toLowerCase().includes(searchLower)) {
          searchResults.push({
            id,
            name: workflowInfo.name,
            type: 'execution',
            workflowId,
            projectId: workflowInfo.projectId,
            projectName: workflowInfo.projectName,
            status,
          });
        }
      });

      // Sort: workflows first, then projects, then executions
      searchResults.sort((a, b) => {
        const typeOrder = { workflow: 0, project: 1, execution: 2 };
        return typeOrder[a.type] - typeOrder[b.type];
      });

      setResults(searchResults.slice(0, 10));
      setSelectedIndex(0);
    } catch (error) {
      console.error('Search failed:', error);
      setResults([]);
    } finally {
      setIsLoading(false);
    }
  }, []);

  // Debounced search
  useEffect(() => {
    const timer = setTimeout(() => {
      search(query);
    }, 200);
    return () => clearTimeout(timer);
  }, [query, search]);

  const handleSelect = useCallback(
    (result: SearchResult) => {
      onClose();
      switch (result.type) {
        case 'workflow':
          if (result.projectId) {
            onSelectWorkflow(result.projectId, result.id);
          }
          break;
        case 'project':
          onSelectProject(result.id);
          break;
        case 'execution':
          if (result.workflowId) {
            onSelectExecution(result.id, result.workflowId);
          }
          break;
      }
    },
    [onClose, onSelectExecution, onSelectProject, onSelectWorkflow]
  );

  // Handle keyboard navigation
  useEffect(() => {
    const handleKeyDown = (e: KeyboardEvent) => {
      if (!isOpen) return;

      switch (e.key) {
        case 'ArrowDown':
          e.preventDefault();
          setSelectedIndex((prev) => Math.min(prev + 1, results.length - 1));
          break;
        case 'ArrowUp':
          e.preventDefault();
          setSelectedIndex((prev) => Math.max(prev - 1, 0));
          break;
        case 'Enter':
          e.preventDefault();
          if (results[selectedIndex]) {
            handleSelect(results[selectedIndex]);
          }
          break;
      }
    };

    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, [isOpen, results, selectedIndex, onClose, handleSelect]);

  // Scroll selected item into view
  useEffect(() => {
    if (resultsRef.current) {
      const selectedElement = resultsRef.current.children[selectedIndex] as HTMLElement;
      if (selectedElement) {
        selectedElement.scrollIntoView({ block: 'nearest' });
      }
    }
  }, [selectedIndex]);


  const handleRun = (e: React.MouseEvent, result: SearchResult) => {
    e.stopPropagation();
    if (result.type === 'workflow') {
      onClose();
      onRunWorkflow(result.id);
    }
  };

  return (
    <ResponsiveDialog
      open={isOpen}
      onClose={onClose}
      title="Search"
      ariaLabel="Search workflows, projects, and executions"
      closeLabel="Close search"
      initialFocusRef={inputRef}
      size="md"
      panelClassName="!bg-[color:var(--color-neutral-gray-900)]"
      contentClassName="!p-0"
      headerActions={<><kbd className="px-1.5 py-0.5 text-xs text-[color:var(--color-neutral-gray-500)] bg-[color:var(--color-neutral-gray-800)] border border-[color:var(--color-neutral-gray-700)] rounded">esc</kbd></>}
      subheader={
        <div className="flex items-center gap-3 px-4 py-3">
          <svg className="w-5 h-5 text-[color:var(--color-neutral-gray-400)]" fill="none" stroke="currentColor" viewBox="0 0 24 24">
            <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M21 21l-6-6m2-5a7 7 0 11-14 0 7 7 0 0114 0z" />
          </svg>
          <input
            ref={inputRef}
            type="text"
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Search workflows, projects, executions..."
            className="flex-1 bg-transparent text-surface placeholder-[color:var(--color-neutral-gray-500)] outline-none text-base"
          />
          {isLoading && (
            <div className="w-4 h-4 border-2 border-[color:var(--color-neutral-gray-600)] border-t-gray-300 rounded-full animate-spin" />
          )}
        </div>
      }
      footer={
        <div className="flex items-center justify-between gap-3 text-xs text-[color:var(--color-neutral-gray-500)]">
          <div className="flex items-center gap-3">
            <span className="flex items-center gap-1"><kbd className="px-1 py-0.5 bg-[color:var(--color-neutral-gray-700)] rounded">↑</kbd><kbd className="px-1 py-0.5 bg-[color:var(--color-neutral-gray-700)] rounded">↓</kbd>to navigate</span>
            <span className="flex items-center gap-1"><kbd className="px-1 py-0.5 bg-[color:var(--color-neutral-gray-700)] rounded">↵</kbd>to select</span>
          </div>
          <span><kbd className="px-1.5 py-0.5 bg-[color:var(--color-neutral-gray-700)] rounded">⌘K</kbd> to search</span>
        </div>
      }
    >
        <div ref={resultsRef} className="max-h-80 overflow-y-auto">
          {query && results.length === 0 && !isLoading && (
            <div className="px-4 py-8 text-center text-[color:var(--color-neutral-gray-500)]">
              No results found for "{query}"
            </div>
          )}

          {results.map((result, index) => (
            <div
              key={`${result.type}-${result.id}`}
              onClick={() => handleSelect(result)}
              className={`flex items-center gap-3 px-4 py-3 cursor-pointer transition-colors ${
                index === selectedIndex ? 'bg-[color:var(--color-neutral-gray-800)]' : 'hover:bg-[color:var(--color-neutral-gray-800)]/50'
              }`}
            >
              {/* Icon */}
              <div className={`flex items-center justify-center w-8 h-8 rounded-lg ${
                result.type === 'workflow' ? 'bg-[color:var(--color-primary-blue-500)]/20 text-[color:var(--color-primary-blue-400)]' :
                result.type === 'project' ? 'bg-[color:var(--color-accent-purple-500)]/20 text-[color:var(--color-accent-purple-400)]' :
                'bg-[color:var(--color-success-green-500)]/20 text-[color:var(--color-success-green-400)]'
              }`}>
                {result.type === 'workflow' && (
                  <svg className="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M9 5H7a2 2 0 00-2 2v12a2 2 0 002 2h10a2 2 0 002-2V7a2 2 0 00-2-2h-2M9 5a2 2 0 002 2h2a2 2 0 002-2M9 5a2 2 0 012-2h2a2 2 0 012 2" />
                  </svg>
                )}
                {result.type === 'project' && (
                  <svg className="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M3 7v10a2 2 0 002 2h14a2 2 0 002-2V9a2 2 0 00-2-2h-6l-2-2H5a2 2 0 00-2 2z" />
                  </svg>
                )}
                {result.type === 'execution' && (
                  <svg className="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M14.752 11.168l-3.197-2.132A1 1 0 0010 9.87v4.263a1 1 0 001.555.832l3.197-2.132a1 1 0 000-1.664z" />
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M21 12a9 9 0 11-18 0 9 9 0 0118 0z" />
                  </svg>
                )}
              </div>

              {/* Content */}
              <div className="flex-1 min-w-0">
                <div className="flex items-center gap-2">
                  <span className="text-surface font-medium truncate">{result.name}</span>
                  <span className="text-xs text-[color:var(--color-neutral-gray-500)] capitalize">{result.type}</span>
                  {result.type === 'execution' && result.status && (
                    <span className={`text-xs px-1.5 py-0.5 rounded ${
                      result.status === 'completed' ? 'bg-[color:var(--color-success-green-500)]/20 text-[color:var(--color-success-green-400)]' :
                      result.status === 'failed' ? 'bg-[color:var(--color-danger-red-500)]/20 text-[color:var(--color-danger-red-400)]' :
                      result.status === 'running' ? 'bg-[color:var(--color-primary-blue-500)]/20 text-[color:var(--color-primary-blue-400)]' :
                      'bg-[color:var(--color-neutral-gray-500)]/20 text-[color:var(--color-neutral-gray-400)]'
                    }`}>
                      {result.status}
                    </span>
                  )}
                </div>
                {result.projectName && (
                  <div className="text-xs text-[color:var(--color-neutral-gray-500)] truncate">
                    in {result.projectName}
                  </div>
                )}
              </div>

              {/* Actions */}
              {result.type === 'workflow' && (
                <button
                  onClick={(e) => handleRun(e, result)}
                  className="px-2 py-1 text-xs text-[color:var(--color-success-green-400)] hover:text-[color:var(--color-success-green-300)] hover:bg-[color:var(--color-success-green-500)]/10 rounded transition-colors"
                  title="Run workflow"
                >
                  <svg className="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                    <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M14.752 11.168l-3.197-2.132A1 1 0 0010 9.87v4.263a1 1 0 001.555.832l3.197-2.132a1 1 0 000-1.664z" />
                  </svg>
                </button>
              )}

              <svg className="w-4 h-4 text-[color:var(--color-neutral-gray-500)]" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M9 5l7 7-7 7" />
              </svg>
            </div>
          ))}
        </div>

    </ResponsiveDialog>
  );
};
