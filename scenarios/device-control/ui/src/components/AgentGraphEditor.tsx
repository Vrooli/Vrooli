import { useEffect, useMemo, useState } from "react";
import { Plus, Trash2 } from "lucide-react";

import type { GraphComponentInfo } from "../api/benchmarks";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { schemaFieldType, type SchemaField } from "../lib/schemaField";

function prettyJSON(value: unknown): string {
  return JSON.stringify(value, null, 2);
}

export function JsonOptionInput({
  field,
  value,
  onChange,
  ariaLabel,
  showDescription = true,
}: {
  field: SchemaField;
  value: unknown;
  onChange: (next: unknown) => void;
  ariaLabel?: string;
  showDescription?: boolean;
}) {
  const { t } = useTranslation();
  const labels = strings.pages.benchmarks;
  const [draft, setDraft] = useState(() => (value === undefined ? "" : prettyJSON(value)));
  const [invalid, setInvalid] = useState(false);
  const serialized = JSON.stringify(value ?? null);
  useEffect(() => {
    setDraft(value === undefined ? "" : prettyJSON(value));
    setInvalid(false);
    // Sync only when the external option value changes (for example after a
    // controller kind switch), not on every local keystroke.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [serialized]);
  return (
    <>
      <textarea
        aria-label={ariaLabel ?? field.name}
        rows={field.multiline ? 5 : 3}
        className="benchmarks-code"
        value={draft}
        onChange={(event) => setDraft(event.target.value)}
        onBlur={() => {
          const raw = draft.trim();
          if (!raw) {
            setInvalid(false);
            onChange(undefined);
            return;
          }
          try {
            onChange(JSON.parse(raw));
            setInvalid(false);
          } catch {
            setInvalid(true);
          }
        }}
      />
      {(showDescription || invalid) && (
        <span className="muted benchmarks-option-description">
          {invalid ? t(labels.jsonValueInvalid) : field.description}
        </span>
      )}
    </>
  );
}

function ScalarControl({
  field,
  value,
  onChange,
  ariaLabel,
}: {
  field: SchemaField;
  value: unknown;
  onChange: (next: unknown) => void;
  ariaLabel: string;
}) {
  const { t } = useTranslation();
  const labels = strings.pages.benchmarks;
  const type = schemaFieldType(field);
  if (type === "boolean") {
    return (
      <input
        type="checkbox"
        aria-label={ariaLabel}
        checked={value === true}
        onChange={(event) => onChange(event.target.checked)}
      />
    );
  }
  if (type === "enum") {
    const current = typeof value === "string" ? value : "";
    return (
      <select
        aria-label={ariaLabel}
        value={current}
        onChange={(event) =>
          onChange(event.target.value === "" ? undefined : event.target.value)
        }
      >
        <option value="">{t(labels.optionDefault)}</option>
        {(field.values ?? []).map((candidate) => (
          <option key={candidate} value={candidate}>
            {candidate}
          </option>
        ))}
      </select>
    );
  }
  if (type === "integer" || type === "number") {
    const current =
      typeof value === "number" || typeof value === "string" ? String(value) : "";
    return (
      <input
        type="number"
        aria-label={ariaLabel}
        step={type === "number" ? "any" : "1"}
        value={current}
        onChange={(event) => {
          const raw = event.target.value.trim();
          if (!raw) {
            onChange(undefined);
            return;
          }
          const parsed = Number(raw);
          if (Number.isFinite(parsed)) onChange(parsed);
        }}
      />
    );
  }
  if (type === "json" || field.multiline) {
    return (
      <JsonOptionInput
        field={field}
        value={value}
        onChange={onChange}
        ariaLabel={ariaLabel}
        showDescription={false}
      />
    );
  }
  const current = typeof value === "string" ? value : "";
  return (
    <input
      type="text"
      aria-label={ariaLabel}
      value={current}
      onChange={(event) =>
        onChange(event.target.value === "" ? undefined : event.target.value)
      }
    />
  );
}

function withoutObjectEntry(source: Record<string, unknown>, key: string): Record<string, unknown> {
  return Object.fromEntries(Object.entries(source).filter(([current]) => current !== key));
}

function withObjectEntry(
  source: Record<string, unknown>,
  key: string,
  value: unknown,
): Record<string, unknown> {
  const next: Record<string, unknown> = {};
  let replaced = false;
  for (const [current, existing] of Object.entries(source)) {
    if (current !== key) {
      next[current] = existing;
      continue;
    }
    replaced = true;
    if (value !== undefined) next[current] = value;
  }
  if (!replaced && value !== undefined) next[key] = value;
  return next;
}

function defaultItemValue(field: SchemaField): unknown {
  const type = schemaFieldType(field);
  switch (type) {
    case "object":
      return {};
    case "array":
      return [];
    case "map":
      return {};
    case "boolean":
      return field.default === "true";
    case "integer":
    case "number": {
      const parsed = Number(field.default ?? "0");
      return Number.isFinite(parsed) ? parsed : 0;
    }
    case "enum":
      return field.default ?? field.values?.[0] ?? "";
    case "string":
      return "";
    default:
      return undefined;
  }
}

function nextMapKey(existing: string[]): string {
  if (!existing.includes("key")) return "key";
  let suffix = 2;
  while (existing.includes(`key_${suffix}`)) suffix += 1;
  return `key_${suffix}`;
}

function SchemaValueEditor({
  field,
  value,
  onChange,
  label,
}: {
  field: SchemaField;
  value: unknown;
  onChange: (next: unknown) => void;
  label?: string;
}) {
  const { t } = useTranslation();
  const labels = strings.pages.benchmarks;
  const type = schemaFieldType(field);
  if (type === "object") {
    const source = asObject(value);
    const fields = field.fields ?? [];
    if (fields.length === 0) {
      return (
        <JsonOptionInput
          field={field}
          value={value}
          onChange={onChange}
          ariaLabel={label ?? field.name}
          showDescription={false}
        />
      );
    }
    const groupLabel = label ?? field.name;
    return (
      <div
        className="benchmarks-schema-object"
        role={groupLabel ? "group" : undefined}
        aria-label={groupLabel || undefined}
      >
        {fields.map((child) => (
          <SchemaFieldEditor
            key={child.name}
            field={child}
            value={source[child.name]}
            onChange={(next) => onChange(withObjectEntry(source, child.name, next))}
          />
        ))}
      </div>
    );
  }
  if (type === "array") {
    const items: unknown[] = Array.isArray(value) ? (value as unknown[]) : [];
    const itemField = field.item;
    if (!itemField) {
      return (
        <JsonOptionInput
          field={field}
          value={value}
          onChange={onChange}
          ariaLabel={label ?? field.name}
          showDescription={false}
        />
      );
    }
    return (
      <div className="benchmarks-schema-array" role="group" aria-label={label ?? field.name}>
        {items.map((item, index) => {
          const itemLabel = t(labels.schemaItemLabel, { index: index + 1 });
          const itemType = schemaFieldType(itemField);
          return (
            <div
              className="benchmarks-schema-item"
              key={index}
              role="group"
              aria-label={itemLabel}
            >
              <SchemaValueEditor
                field={itemField}
                value={item}
                label={
                  itemType === "object"
                    ? undefined
                    : t(labels.schemaItemValue, { index: index + 1 })
                }
                onChange={(next) => {
                  const updated = items.slice();
                  updated[index] = next;
                  onChange(updated);
                }}
              />
              <button
                type="button"
                className="ghost icon"
                aria-label={t(labels.schemaRemoveItem, { index: index + 1 })}
                onClick={() => onChange(items.filter((_, at) => at !== index))}
              >
                <Trash2 size={14} aria-hidden />
              </button>
            </div>
          );
        })}
        <button
          type="button"
          className="ghost"
          onClick={() => onChange([...items, defaultItemValue(itemField)])}
        >
          <Plus size={14} aria-hidden /> {t(labels.schemaAddItem)}
        </button>
      </div>
    );
  }
  if (type === "map") {
    const source = asObject(value);
    const entries = Object.entries(source);
    const itemField = field.item;
    if (!itemField) {
      return (
        <JsonOptionInput
          field={field}
          value={value}
          onChange={onChange}
          ariaLabel={label ?? field.name}
          showDescription={false}
        />
      );
    }
    return (
      <div className="benchmarks-schema-map" role="group" aria-label={label ?? field.name}>
        {entries.map(([key, entryValue], index) => (
          <div
            className="benchmarks-schema-map-row"
            key={index}
            role="group"
            aria-label={t(labels.schemaMapEntry, { index: index + 1 })}
          >
            <label>
              <span className="muted">{t(labels.schemaMapKey, { index: index + 1 })}</span>
              <input
                aria-label={t(labels.schemaMapKey, { index: index + 1 })}
                value={key}
                onChange={(event) => {
                  const next: Record<string, unknown> = {};
                  for (const [current, currentValue] of Object.entries(source)) {
                    if (current === key) next[event.target.value] = currentValue;
                    else next[current] = currentValue;
                  }
                  onChange(next);
                }}
              />
            </label>
            <SchemaValueEditor
              field={itemField}
              value={entryValue}
              label={t(labels.schemaMapValue, { index: index + 1 })}
              onChange={(next) => onChange(withObjectEntry(source, key, next))}
            />
            <button
              type="button"
              className="ghost icon"
              aria-label={t(labels.schemaRemoveEntry, { index: index + 1 })}
              onClick={() => onChange(withoutObjectEntry(source, key))}
            >
              <Trash2 size={14} aria-hidden />
            </button>
          </div>
        ))}
        <button
          type="button"
          className="ghost"
          onClick={() => {
            const key = nextMapKey(Object.keys(source));
            onChange(withObjectEntry(source, key, defaultItemValue(itemField)));
          }}
        >
          <Plus size={14} aria-hidden /> {t(labels.schemaAddEntry)}
        </button>
      </div>
    );
  }
  return (
    <ScalarControl
      field={field}
      value={value}
      ariaLabel={label ?? field.name}
      onChange={onChange}
    />
  );
}

export function SchemaFieldEditor({
  field,
  value,
  onChange,
}: {
  field: SchemaField;
  value: unknown;
  onChange: (next: unknown) => void;
}) {
  const type = schemaFieldType(field);
  if (type === "object" || type === "array" || type === "map") {
    return (
      <div className="benchmarks-option benchmarks-schema-composite">
        <span className="muted">{field.name}</span>
        <SchemaValueEditor field={field} value={value} onChange={onChange} />
        <span className="muted benchmarks-option-description">{field.description}</span>
      </div>
    );
  }
  if (type === "boolean") {
    return (
      <div className="benchmarks-option">
        <label className="benchmarks-option-checkbox">
          <input
            type="checkbox"
            checked={value === true}
            onChange={(event) => onChange(event.target.checked)}
          />
          <span>{field.name}</span>
        </label>
        <span className="muted benchmarks-option-description">{field.description}</span>
      </div>
    );
  }
  if (type === "json" || field.multiline) {
    return (
      <div className="benchmarks-option">
        <label>
          <span className="muted">{field.name}</span>
          <JsonOptionInput field={field} value={value} onChange={onChange} showDescription={false} />
        </label>
        <span className="muted benchmarks-option-description">{field.description}</span>
      </div>
    );
  }
  return (
    <div className="benchmarks-option">
      <label>
        <span className="muted">{field.name}</span>
        <ScalarControl field={field} value={value} onChange={onChange} ariaLabel={field.name} />
      </label>
      <span className="muted benchmarks-option-description">{field.description}</span>
    </div>
  );
}

type GraphNode = {
  id: string;
  type: string;
  inputs?: string[];
  when?: unknown;
  config?: Record<string, unknown>;
  [key: string]: unknown;
};

function asObject(value: unknown): Record<string, unknown> {
  return value && typeof value === "object" && !Array.isArray(value)
    ? (value as Record<string, unknown>)
    : {};
}

function graphNodes(value: unknown): GraphNode[] {
  const raw = asObject(value).nodes;
  if (!Array.isArray(raw)) return [];
  return raw
    .filter((item): item is Record<string, unknown> => Boolean(item) && typeof item === "object" && !Array.isArray(item))
    .map((item, index) => ({
      ...item,
      id: typeof item.id === "string" ? item.id : `node-${index + 1}`,
      type: typeof item.type === "string" ? item.type : "",
      inputs: Array.isArray(item.inputs) ? item.inputs.map(String) : undefined,
      config: item.config && typeof item.config === "object" && !Array.isArray(item.config)
        ? (item.config as Record<string, unknown>)
        : undefined,
    }));
}

function parseInputs(raw: string): string[] | undefined {
  const values = raw
    .split(",")
    .map((item) => item.trim())
    .filter(Boolean);
  return values.length > 0 ? values : undefined;
}

export function AgentGraphEditor({
  value,
  components,
  onChange,
}: {
  value: unknown;
  components: GraphComponentInfo[];
  onChange: (next: Record<string, unknown>) => void;
}) {
  const { t } = useTranslation();
  const labels = strings.pages.benchmarks;
  const graph = useMemo(() => asObject(value), [value]);
  const nodes = useMemo(() => graphNodes(value), [value]);
  const output = typeof graph.output === "string" ? graph.output : "";
  const componentByType = useMemo(
    () => new Map(components.map((component) => [component.type, component])),
    [components],
  );
  const outputOptions = useMemo(() => {
    const ids = nodes.map((node) => node.id).filter(Boolean);
    if (output && !ids.includes(output)) ids.push(output);
    return ids;
  }, [nodes, output]);

  const commit = (nextNodes: GraphNode[], nextOutput = output) => {
    const next: Record<string, unknown> = { ...graph, nodes: nextNodes, output: nextOutput };
    if (nextOutput === "") delete next.output;
    onChange(next);
  };

  const replaceNode = (index: number, nextNode: GraphNode) => {
    commit(nodes.map((node, at) => (at === index ? nextNode : node)));
  };

  const updateNode = (index: number, patch: Partial<GraphNode>) => {
    const current = nodes[index];
    if (!current) return;
    let next: GraphNode = { ...current, ...patch };
    const omitted: string[] = [];
    if (!next.inputs || next.inputs.length === 0) omitted.push("inputs");
    if (!next.config || Object.keys(next.config).length === 0) omitted.push("config");
    if (omitted.length > 0) {
      next = Object.fromEntries(
        Object.entries(next).filter(([key]) => !omitted.includes(key)),
      ) as GraphNode;
    }
    replaceNode(index, next);
  };

  const updateConfig = (index: number, name: string, nextValue: unknown) => {
    const current = nodes[index];
    if (!current) return;
    const existing = current.config ?? {};
    const config =
      nextValue === undefined
        ? (Object.fromEntries(
            Object.entries(existing).filter(([key]) => key !== name),
          ) as Record<string, unknown>)
        : { ...existing, [name]: nextValue };
    updateNode(index, { config });
  };

  const addNode = () => {
    const used = new Set(nodes.map((node) => node.id));
    let sequence = nodes.length + 1;
    while (used.has(`node-${sequence}`)) sequence += 1;
    const preferred =
      components.find((component) => component.family === "observation") ?? components[0];
    commit([
      ...nodes,
      {
        id: `node-${sequence}`,
        type: preferred?.type ?? "",
      },
    ]);
  };

  return (
    <div className="benchmarks-graph">
      <div className="row wrap benchmarks-graph-toolbar">
        <label className="grow">
          <span className="muted">{t(labels.graphOutputLabel)}</span>
          <select
            aria-label={t(labels.graphOutputLabel)}
            value={output}
            onChange={(event) => commit(nodes, event.target.value)}
          >
            <option value="">{t(labels.graphOutputPlaceholder)}</option>
            {outputOptions.map((id) => (
              <option key={id} value={id}>
                {id}
              </option>
            ))}
          </select>
        </label>
        <button type="button" className="ghost" onClick={addNode} disabled={components.length === 0}>
          <Plus size={15} aria-hidden /> {t(labels.graphAddNode)}
        </button>
      </div>
      {nodes.length === 0 ? (
        <p className="muted">{t(labels.graphNoNodes)}</p>
      ) : (
        <ol className="benchmarks-graph-nodes" aria-label={t(labels.graphNodesLabel, { count: nodes.length })}>
          {nodes.map((node, index) => {
            const component = componentByType.get(node.type);
            const config = node.config ?? {};
            return (
              <li key={index} className="benchmarks-graph-node" data-testid="benchmarks-graph-node">
                <div className="row wrap benchmarks-graph-node-header">
                  <label className="grow">
                    <span className="muted">{t(labels.graphNodeIdLabel)}</span>
                    <input
                      aria-label={t(labels.graphNodeId, { index: index + 1 })}
                      value={node.id}
                      onChange={(event) => updateNode(index, { id: event.target.value })}
                    />
                  </label>
                  <label className="grow">
                    <span className="muted">{t(labels.graphNodeTypeLabel)}</span>
                    <select
                      aria-label={t(labels.graphNodeType, { index: index + 1 })}
                      value={node.type}
                      onChange={(event) => {
                        const nextNode = Object.fromEntries(
                          Object.entries({ ...node, type: event.target.value }).filter(
                            ([key]) => key !== "config",
                          ),
                        ) as GraphNode;
                        replaceNode(index, nextNode);
                      }}
                    >
                      {!componentByType.has(node.type) && (
                        <option value={node.type}>{node.type || t(labels.graphNodeTypeUnknown)}</option>
                      )}
                      {components.map((candidate) => (
                        <option key={candidate.type} value={candidate.type}>
                          {candidate.type} · {candidate.family}
                        </option>
                      ))}
                    </select>
                  </label>
                  <button
                    type="button"
                    className="ghost icon"
                    aria-label={t(labels.graphRemoveNode, { index: index + 1 })}
                    onClick={() => commit(nodes.filter((_, at) => at !== index))}
                  >
                    <Trash2 size={15} aria-hidden />
                  </button>
                </div>
                <label>
                  <span className="muted">{t(labels.graphNodeInputsLabel)}</span>
                  <input
                    aria-label={t(labels.graphNodeInputs, { index: index + 1 })}
                    placeholder={t(labels.graphNodeInputsHint)}
                    value={(node.inputs ?? []).join(", ")}
                    onChange={(event) =>
                      updateNode(index, { inputs: parseInputs(event.target.value) })
                    }
                  />
                </label>
                {component?.description && (
                  <small className="muted benchmarks-option-description">{component.description}</small>
                )}
                {component?.fields && component.fields.length > 0 && (
                  <div
                    className="benchmarks-graph-config"
                    role="group"
                    aria-label={t(labels.graphNodeConfig, { index: index + 1 })}
                  >
                    {component.fields.map((field) => (
                      <SchemaFieldEditor
                        key={field.name}
                        field={field}
                        value={config[field.name]}
                        onChange={(next) => updateConfig(index, field.name, next)}
                      />
                    ))}
                  </div>
                )}
              </li>
            );
          })}
        </ol>
      )}
    </div>
  );
}
