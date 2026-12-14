import {
  Fragment,
  Profiler,
  memo,
  useCallback,
  useDeferredValue,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { ChevronDown, Code, HelpCircle, History, Search, Star } from "lucide-react";
import {
  NODE_CATEGORIES,
  WORKFLOW_NODE_DEFINITIONS,
  type NodeCategory,
  type WorkflowNodeDefinition,
} from "@constants/nodeCategories";
import { selectors } from "@constants/selectors";
import { MarkdownRenderer } from "@vrooli/react-component-library/markdown-renderer/0";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { openExternalMarkdownLink } from "@/lib/markdownLinks";
import { getNodeDocumentation } from "@/domains/docs/content/nodeDocumentation";
import { onProfilerRender } from "@/lib/profiler";

const FAVORITES_KEY = "bas.palette.favorites";
const RECENTS_KEY = "bas.palette.recents";
const EXPANDED_KEY = "bas.palette.categories";
const MAX_FAVORITES = 5;
const MAX_RECENTS = 5;
const DEFAULT_EXPANDED_IDS = NODE_CATEGORIES.filter(
  (category) => category.defaultExpanded,
).map((c) => c.id);

interface CategoryWithNodes extends NodeCategory {
  resolvedNodes: WorkflowNodeDefinition[];
}

const normalizeQuery = (value: string) => value.trim().toLowerCase();

const escapeRegExp = (value: string) =>
  value.replace(/[-/\\^$*+?.()|[\]{}]/g, "\\$&");

const fuzzyMatch = (value: string, query: string) => {
  if (!query) {
    return true;
  }
  let queryIndex = 0;
  const lowerValue = value.toLowerCase();
  const lowerQuery = query.toLowerCase();
  for (
    let i = 0;
    i < lowerValue.length && queryIndex < lowerQuery.length;
    i += 1
  ) {
    if (lowerValue[i] === lowerQuery[queryIndex]) {
      queryIndex += 1;
    }
  }
  return queryIndex === lowerQuery.length;
};

const matchesQuery = (node: WorkflowNodeDefinition, query: string) => {
  if (!query) {
    return true;
  }
  const haystacks = [node.label, node.description, ...(node.keywords ?? [])];
  return haystacks.some((value) => {
    const lower = value.toLowerCase();
    return lower.includes(query) || fuzzyMatch(lower, query);
  });
};

const highlightText = (text: string, query: string) => {
  if (!query) {
    return text;
  }
  const safeQuery = escapeRegExp(query);
  const splitRegex = new RegExp(`(${safeQuery})`, "ig");
  const matchRegex = new RegExp(`^${safeQuery}$`, "i");
  const parts = text.split(splitRegex);
  return parts.map((part, index) =>
    matchRegex.test(part) ? (
      <mark
        key={`${part}-${index}`}
        className="bg-flow-accent/20 text-flow-accent rounded px-0.5"
      >
        {part}
      </mark>
    ) : (
      <Fragment key={`${part}-${index}`}>{part}</Fragment>
    ),
  );
};

interface NodeCardProps {
  node: WorkflowNodeDefinition;
  onDragStart: (event: React.DragEvent<HTMLDivElement>, type: string) => void;
  onToggleFavorite: (type: string) => void;
  onShowHelp: (type: string) => void;
  isFavorite: boolean;
  searchTerm: string;
}

const NodeCard = memo(function NodeCard({
  node,
  onDragStart,
  onToggleFavorite,
  onShowHelp,
  isFavorite,
  searchTerm,
}: NodeCardProps) {
  const Icon = node.icon;
  const highlightedLabel = useMemo(
    () => highlightText(node.label, searchTerm),
    [node.label, searchTerm],
  );
  const highlightedDescription = useMemo(
    () => highlightText(node.description, searchTerm),
    [node.description, searchTerm],
  );

  return (
    <Profiler id="NodeCard" onRender={onProfilerRender}>
      <div
        data-node-type={node.type}
        draggable
        onDragStart={(event) => onDragStart(event, node.type)}
        className="relative bg-flow-bg border border-[color:var(--color-neutral-gray-700)] rounded-lg p-3 cursor-move hover:border-flow-accent transition-colors group"
        data-testid={selectors.nodePalette.card({ type: node.type })}
      >
        {/* Action buttons */}
        <div className="absolute right-2 top-2 flex items-center gap-1">
          <button
            type="button"
            aria-label={`View ${node.label} documentation`}
            className="text-[color:var(--color-neutral-gray-500)] hover:text-flow-accent opacity-0 group-hover:opacity-100 transition-opacity"
            onClick={(event) => {
              event.stopPropagation();
              event.preventDefault();
              onShowHelp(node.type);
            }}
            data-testid={selectors.nodePalette.helpButton({
              type: node.type,
            })}
          >
            <HelpCircle size={14} />
          </button>
          <button
            type="button"
            aria-label={`${isFavorite ? "Remove" : "Add"} ${node.label} ${isFavorite ? "from" : "to"} favorites`}
            aria-pressed={isFavorite}
            className="text-[color:var(--color-neutral-gray-500)] hover:text-[color:var(--color-warning-yellow-300)]"
            onClick={(event) => {
              event.stopPropagation();
              event.preventDefault();
              onToggleFavorite(node.type);
            }}
            data-testid={selectors.nodePalette.favoriteButton({
              type: node.type,
            })}
          >
            <Star
              size={14}
              className={isFavorite ? "text-[color:var(--color-warning-yellow-300)]" : "text-[color:var(--color-neutral-gray-500)]"}
              fill={isFavorite ? "currentColor" : "none"}
            />
          </button>
        </div>
        <div className="flex items-start gap-3">
          <div
            className={`mt-0.5 ${node.color} group-hover:scale-110 transition-transform`}
          >
            <Icon size={18} />
          </div>
          <div className="flex-1 pr-10">
            <div className="font-medium text-sm text-surface mb-0.5">
              {highlightedLabel}
            </div>
            <div className="text-xs text-[color:var(--color-neutral-gray-500)]">
              {highlightedDescription}
            </div>
          </div>
        </div>
      </div>
    </Profiler>
  );
});

NodeCard.displayName = "NodeCard";

/**
 * Node Help Panel - Shows documentation for a specific node type
 */
function NodeHelpPanel({ nodeType }: { nodeType: string }) {
  const doc = getNodeDocumentation(nodeType);
  const nodeDef = WORKFLOW_NODE_DEFINITIONS[nodeType];

  if (!doc) {
    return (
      <div className="p-4 text-center text-[color:var(--color-neutral-gray-500)]">
        <p>No documentation available for this node type.</p>
      </div>
    );
  }

  const Icon = nodeDef?.icon;

  return (
    <div className="flex flex-col h-full bg-flow-node border-l border-[color:var(--color-neutral-gray-700)]">
      {/* Content */}
      <div className="p-4">
        {Icon && <Icon size={18} aria-hidden="true" className={nodeDef?.color || "text-[color:var(--color-neutral-gray-400)]"} />}
        <div className="text-xs text-[color:var(--color-neutral-gray-500)] mb-3">
          {doc.category} • Type: <code className="text-[color:var(--color-warning-amber-300)]">{doc.type}</code>
        </div>
        <MarkdownRenderer content={doc.content} onLinkClick={openExternalMarkdownLink} />
      </div>
    </div>
  );
}

function NodePalette() {
  const [searchTerm, setSearchTerm] = useState("");
  const [favorites, setFavorites] = useState<Set<string>>(new Set());
  const [recents, setRecents] = useState<string[]>([]);
  const [expandedCategories, setExpandedCategories] = useState<Set<string>>(
    () => new Set(DEFAULT_EXPANDED_IDS),
  );
  const [quickAccessExpanded, setQuickAccessExpanded] = useState(true);
  const [hydrated, setHydrated] = useState(false);
  const [helpNodeType, setHelpNodeType] = useState<string | null>(null);
  const searchInputRef = useRef<HTMLInputElement | null>(null);

  const deferredSearchTerm = useDeferredValue(searchTerm);
  const normalizedQuery = useMemo(
    () => normalizeQuery(deferredSearchTerm),
    [deferredSearchTerm],
  );

  const showHelp = useCallback((nodeType: string) => {
    setHelpNodeType(nodeType);
  }, []);

  const closeHelp = useCallback(() => {
    setHelpNodeType(null);
  }, []);

  const isValidNodeType = useCallback(
    (nodeType: string) => Boolean(WORKFLOW_NODE_DEFINITIONS[nodeType]),
    [],
  );

  useEffect(() => {
    if (typeof window === "undefined") {
      setHydrated(true);
      return;
    }

    try {
      const storedFavorites = window.localStorage.getItem(FAVORITES_KEY);
      if (storedFavorites) {
        const parsed: unknown = JSON.parse(storedFavorites);
        if (Array.isArray(parsed)) {
          setFavorites(
            new Set(
              parsed.filter(
                (value): value is string =>
                  typeof value === "string" && isValidNodeType(value),
              ),
            ),
          );
        }
      }

      const storedRecents = window.localStorage.getItem(RECENTS_KEY);
      if (storedRecents) {
        const parsed: unknown = JSON.parse(storedRecents);
        if (Array.isArray(parsed)) {
          setRecents(
            parsed
              .filter(
                (value): value is string =>
                  typeof value === "string" && isValidNodeType(value),
              )
              .slice(0, MAX_RECENTS),
          );
        }
      }

      const storedExpanded = window.localStorage.getItem(EXPANDED_KEY);
      if (storedExpanded) {
        const parsed: unknown = JSON.parse(storedExpanded);
        if (Array.isArray(parsed)) {
          setExpandedCategories(
            new Set(
              parsed.filter(
                (value): value is string => typeof value === "string",
              ),
            ),
          );
        }
      }
    } catch {
      // Ignore malformed localStorage payloads and fall back to defaults.
    } finally {
      setHydrated(true);
    }
  }, [isValidNodeType]);

  useEffect(() => {
    if (!hydrated || typeof window === "undefined") {
      return;
    }
    window.localStorage.setItem(
      FAVORITES_KEY,
      JSON.stringify(Array.from(favorites)),
    );
  }, [favorites, hydrated]);

  useEffect(() => {
    if (!hydrated || typeof window === "undefined") {
      return;
    }
    window.localStorage.setItem(RECENTS_KEY, JSON.stringify(recents));
  }, [recents, hydrated]);

  useEffect(() => {
    if (!hydrated || typeof window === "undefined") {
      return;
    }
    window.localStorage.setItem(
      EXPANDED_KEY,
      JSON.stringify(Array.from(expandedCategories)),
    );
  }, [expandedCategories, hydrated]);

  // Focus node search when the centralized shortcut system triggers it
  // The Cmd+K shortcut is now handled globally in App.tsx
  // which will dispatch focus to this input when in workflow-builder context

  const toggleFavorite = useCallback((nodeType: string) => {
    setFavorites((prev) => {
      const next = new Set(prev);
      if (next.has(nodeType)) {
        next.delete(nodeType);
        return next;
      }
      if (next.size >= MAX_FAVORITES) {
        const first = next.values().next();
        if (!first.done) {
          next.delete(first.value);
        }
      }
      next.add(nodeType);
      return next;
    });
  }, []);

  const recordRecent = useCallback((nodeType: string) => {
    setRecents((prev) => {
      const filtered = prev.filter((value) => value !== nodeType);
      filtered.unshift(nodeType);
      return filtered.slice(0, MAX_RECENTS);
    });
  }, []);

  const handleDragStart = useCallback(
    (event: React.DragEvent<HTMLDivElement>, nodeType: string) => {
      event.dataTransfer.setData("nodeType", nodeType);
      event.dataTransfer.effectAllowed = "move";
      recordRecent(nodeType);
      if (normalizedQuery) {
        setSearchTerm("");
      }
    },
    [normalizedQuery, recordRecent],
  );

  const toggleCategory = useCallback((categoryId: string) => {
    setExpandedCategories((prev) => {
      const next = new Set(prev);
      if (next.has(categoryId)) {
        next.delete(categoryId);
      } else {
        next.add(categoryId);
      }
      return next;
    });
  }, []);

  const filteredCategories = useMemo<CategoryWithNodes[]>(() => {
    return NODE_CATEGORIES.map((category) => {
      const resolvedNodes = category.nodes
        .map((nodeType) => WORKFLOW_NODE_DEFINITIONS[nodeType])
        .filter((node): node is WorkflowNodeDefinition => Boolean(node))
        .filter((node) => matchesQuery(node, normalizedQuery));

      if (normalizedQuery && resolvedNodes.length === 0) {
        return null;
      }

      return { ...category, resolvedNodes } satisfies CategoryWithNodes;
    }).filter((category): category is CategoryWithNodes => Boolean(category));
  }, [normalizedQuery]);

  const favoriteNodes = useMemo(
    () =>
      Array.from(favorites)
        .map((nodeType) => WORKFLOW_NODE_DEFINITIONS[nodeType])
        .filter((node): node is WorkflowNodeDefinition => Boolean(node)),
    [favorites],
  );

  const recentNodes = useMemo(
    () =>
      recents
        .filter((nodeType) => !favorites.has(nodeType))
        .map((nodeType) => WORKFLOW_NODE_DEFINITIONS[nodeType])
        .filter((node): node is WorkflowNodeDefinition => Boolean(node)),
    [recents, favorites],
  );

  const totalVisibleNodes = useMemo(
    () => filteredCategories.reduce(
      (sum, category) => sum + category.resolvedNodes.length,
      0,
    ),
    [filteredCategories],
  );
  const showQuickAccess = favoriteNodes.length > 0 || recentNodes.length > 0;

  return (
    <Profiler id="NodePalette" onRender={onProfilerRender}>
      <div
        className="flex-1 overflow-y-auto p-3"
        data-testid={selectors.nodePalette.container}
      >
      <div className="mb-3">
        <h3 className="text-xs font-semibold text-[color:var(--color-neutral-gray-500)] uppercase tracking-wider mb-2">
          Node Library
        </h3>
        <div className="relative">
          <Search
            size={14}
            className="absolute left-3 top-1/2 -translate-y-1/2 text-[color:var(--color-neutral-gray-500)]"
          />
          <input
            ref={searchInputRef}
            type="search"
            value={searchTerm}
            onChange={(event) => setSearchTerm(event.target.value)}
            onKeyDown={(event) => {
              if (event.key === "Escape" && searchTerm) {
                setSearchTerm("");
              }
            }}
            placeholder="Search nodes (Cmd/Ctrl + K)"
            className="w-full bg-flow-bg border border-[color:var(--color-neutral-gray-700)] rounded-lg py-2 pl-9 pr-3 text-sm text-surface placeholder:text-[color:var(--color-neutral-gray-500)] focus:outline-none focus:border-flow-accent"
            data-testid={selectors.nodePalette.searchInput}
          />
        </div>
      </div>

      {showQuickAccess && (
        <div
          className="mb-4 border border-[color:var(--color-neutral-gray-700)] rounded-lg"
          data-testid={selectors.nodePalette.quickAccess}
        >
          <button
            type="button"
            className="w-full flex items-center justify-between px-3 py-2 text-xs font-semibold text-[color:var(--color-neutral-gray-400)] uppercase tracking-wide"
            onClick={() => setQuickAccessExpanded((value) => !value)}
            aria-expanded={quickAccessExpanded}
            data-testid={selectors.nodePalette.quickAccessToggle}
          >
            <span className="flex items-center gap-2">
              <History size={14} className="text-flow-accent" />
              Quick Access
            </span>
            <ChevronDown
              size={14}
              className={`transition-transform ${quickAccessExpanded ? "rotate-0" : "-rotate-90"}`}
            />
          </button>
          <div
            className={`overflow-hidden transition-[max-height] duration-300 ${quickAccessExpanded ? "max-h-[600px]" : "max-h-0"}`}
          >
            <div className="p-3 space-y-3">
              {favoriteNodes.length > 0 && (
                <div data-testid={selectors.nodePalette.favorites.section}>
                  <div className="text-xs text-[color:var(--color-neutral-gray-400)] uppercase font-semibold mb-2">
                    Favorites
                  </div>
                  <div className="space-y-2">
                    {favoriteNodes.map((node) => (
                      <NodeCard
                        key={`favorite-${node.type}`}
                        node={node}
                        onDragStart={handleDragStart}
                        onToggleFavorite={toggleFavorite}
                        onShowHelp={showHelp}
                        isFavorite
                        searchTerm={normalizedQuery}
                      />
                    ))}
                  </div>
                </div>
              )}

              {recentNodes.length > 0 && (
                <div data-testid={selectors.nodePalette.recents.section}>
                  <div className="flex items-center justify-between mb-2">
                    <div className="text-xs text-[color:var(--color-neutral-gray-400)] uppercase font-semibold">
                      Recent
                    </div>
                    <button
                      type="button"
                      className="text-[11px] text-[color:var(--color-neutral-gray-500)] hover:text-[color:var(--color-neutral-gray-300)]"
                      onClick={() => setRecents([])}
                      data-testid={selectors.nodePalette.recents.clearButton}
                    >
                      Clear
                    </button>
                  </div>
                  <div className="space-y-2">
                    {recentNodes.map((node) => (
                      <NodeCard
                        key={`recent-${node.type}`}
                        node={node}
                        onDragStart={handleDragStart}
                        onToggleFavorite={toggleFavorite}
                        onShowHelp={showHelp}
                        isFavorite={favorites.has(node.type)}
                        searchTerm={normalizedQuery}
                      />
                    ))}
                  </div>
                </div>
              )}
            </div>
          </div>
        </div>
      )}

      <div className="space-y-3">
        {filteredCategories.map((category) => {
          const categoryExpanded = normalizedQuery
            ? true
            : expandedCategories.has(category.id);
          const CategoryIcon = category.icon;

          return (
            <div
              key={category.id}
              className="border border-[color:var(--color-neutral-gray-800)] rounded-lg"
              data-testid={selectors.nodePalette.category({
                category: category.id,
              })}
            >
              <button
                type="button"
                className="w-full flex items-center gap-3 px-3 py-2 text-left"
                onClick={() => toggleCategory(category.id)}
                aria-expanded={categoryExpanded}
                aria-controls={`${category.id}-nodes`}
                disabled={Boolean(normalizedQuery)}
                data-testid={selectors.nodePalette.categoryToggle({
                  category: category.id,
                })}
              >
                <div className="flex items-center gap-2">
                  <CategoryIcon size={16} className="text-flow-accent" />
                  <div>
                    <div className="text-sm font-semibold text-surface">
                      {category.label}
                    </div>
                    <div className="text-[11px] text-[color:var(--color-neutral-gray-500)]">
                      {category.description}
                    </div>
                  </div>
                </div>
                <ChevronDown
                  size={14}
                  className={`ml-auto text-[color:var(--color-neutral-gray-500)] transition-transform ${categoryExpanded ? "rotate-0" : "-rotate-90"}`}
                />
              </button>
              <div
                id={`${category.id}-nodes`}
                className={`overflow-hidden transition-[max-height] duration-300 ${categoryExpanded ? "max-h-[999px]" : "max-h-0"}`}
              >
                <div className="p-3 space-y-2">
                  {category.resolvedNodes.map((node) => (
                    <NodeCard
                      key={node.type}
                      node={node}
                      onDragStart={handleDragStart}
                      onToggleFavorite={toggleFavorite}
                      onShowHelp={showHelp}
                      isFavorite={favorites.has(node.type)}
                      searchTerm={normalizedQuery}
                    />
                  ))}
                </div>
              </div>
            </div>
          );
        })}
      </div>

      {normalizedQuery && totalVisibleNodes === 0 && (
        <div
          className="mt-4 text-center text-sm text-[color:var(--color-neutral-gray-500)]"
          data-testid={selectors.nodePalette.noResults}
        >
          No nodes match "{searchTerm}". Try a different keyword.
        </div>
      )}

      <div className="mt-6 p-3 bg-flow-bg rounded-lg border border-[color:var(--color-neutral-gray-700)]">
        <div className="flex items-center gap-2 mb-2">
          <Code size={16} className="text-flow-accent" />
          <span className="text-xs font-semibold text-[color:var(--color-neutral-gray-400)]">PRO TIP</span>
        </div>
        <p className="text-xs text-[color:var(--color-neutral-gray-500)]">
          Drag nodes from any category or quick access list onto the canvas.
          Favorites pin essential actions, and Cmd/Ctrl + K jumps to search
          instantly.
        </p>
      </div>

      {/* Node Help Modal */}
      <ResponsiveDialog
        open={Boolean(helpNodeType)}
        onClose={closeHelp}
        title={helpNodeType ? getNodeDocumentation(helpNodeType)?.name ?? "Node help" : "Node help"}
        closeLabel="Close node help"
        size="lg"
        testId="node-palette.help-dialog"
      >
        {helpNodeType && <NodeHelpPanel nodeType={helpNodeType} />}
      </ResponsiveDialog>
      </div>
    </Profiler>
  );
}

export default NodePalette;
