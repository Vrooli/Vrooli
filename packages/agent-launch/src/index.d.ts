import type { ComponentType, ReactNode } from "react";

// ---------------------------------------------------------------------------
// schema
// ---------------------------------------------------------------------------

export type FieldKind = "text" | "textarea" | "number" | "select" | "segmented" | "checkbox" | "path-list" | "readonly";
export declare const FIELD_KINDS: readonly FieldKind[];

export interface SelectOption {
  value: string;
  label: string;
  description?: string | null;
  disabled?: boolean;
}

export interface LaunchField {
  id: string;
  kind: FieldKind;
  label: string;
  help: string | null;
  placeholder?: string;
  required: boolean;
  options?: SelectOption[];
  optionsFrom?: string | null;
  emptyOptionLabel?: string | null;
  default?: unknown;
  min?: number;
  max?: number;
  step?: number;
  rows?: number;
  unit?: string | null;
  visibleWhen?: ((values: Record<string, unknown>) => boolean) | null;
  enabledWhen?: ((values: Record<string, unknown>) => boolean) | null;
  validate?: ((value: unknown, values: Record<string, unknown>) => string | null) | null;
  testId?: string | null;
  ariaLabel?: string | null;
  colSpan: 1 | 2;
  summary?: boolean | ((value: unknown, values: Record<string, unknown>) => string | null);
  render?: (values: Record<string, unknown>) => ReactNode;
}

export interface LaunchFieldGroup {
  id: string;
  title: string;
  description: string | null;
  kind: "fields";
  fields: LaunchField[];
  collapsible: boolean;
  initiallyOpen: boolean;
}

export interface PermissionStatementDeclaration {
  id: string;
  title: string;
  detail: string | null;
  decision: string;
  source: string;
  when?: ((values: Record<string, unknown>) => boolean) | null;
}

export interface LaunchPermissionGroup {
  id: string;
  title: string;
  description: string | null;
  kind: "permission";
  fields: LaunchField[];
  statements: PermissionStatementDeclaration[];
  showCatalogRules: boolean;
  showRoleAccess: boolean;
}

export type LaunchGroup = LaunchFieldGroup | LaunchPermissionGroup;

export interface AgentLaunchSchema {
  version: number;
  id: string;
  title: string;
  description: string | null;
  groups: LaunchGroup[];
}

export declare function defineField(input: Partial<LaunchField> & { id: string; kind: FieldKind }): LaunchField;
export declare function defineGroup(input: { id: string; kind?: string } & Record<string, unknown>): LaunchGroup;
export declare function definePermissionGroup(input: Partial<LaunchPermissionGroup> & { id?: string }): LaunchPermissionGroup;
export declare function createLaunchSchema(input: { groups: Array<Record<string, unknown>>; id?: string; title?: string; description?: string; version?: number }): AgentLaunchSchema;
export declare function fieldsOf(schema: AgentLaunchSchema): LaunchField[];
export declare function isVisible(field: LaunchField, values: Record<string, unknown>): boolean;
export declare function isEnabled(field: LaunchField, values: Record<string, unknown>): boolean;
export declare function visibleFields(schema: AgentLaunchSchema, values: Record<string, unknown>): LaunchField[];
export declare function applyDefaults(schema: AgentLaunchSchema, values?: Record<string, unknown>): Record<string, unknown>;
export declare function validateValue(field: LaunchField, value: unknown, values?: Record<string, unknown>): string | null;
export declare function validateValues(schema: AgentLaunchSchema, values: Record<string, unknown>): { valid: boolean; errors: Record<string, string> };

// ---------------------------------------------------------------------------
// catalog
// ---------------------------------------------------------------------------

export interface RoleCandidate {
  runner: string;
  resourceRole: string;
}

export interface CatalogRole {
  roleRef: string;
  intent: string;
  description: string;
  candidates: RoleCandidate[];
  browserCandidates: RoleCandidate[];
  managedBrowser: boolean;
  selectedTabBrowser: boolean;
}

export interface RoleCatalog {
  defaultRole: string;
  roles: CatalogRole[];
}

export interface PermissionRule {
  id: string;
  action: "allow" | "ask" | "deny";
  matcher: { kind: string; pattern: string } | null;
  rationale: string;
  owner: string;
  targetScope: string;
  requiresHardEnforcement: boolean;
}

export interface PermissionCatalog {
  catalogId: string | null;
  scopes: string[];
  rules: PermissionRule[];
}

export interface PermissionStatement {
  id: string;
  decision: string;
  tone: "success" | "warning" | "danger" | "info";
  title: string;
  detail: string | null;
  source: string;
}

export declare const DECISIONS: readonly string[];
export declare function describeMatcher(matcher: { kind: string; pattern: string } | null): { label: string; pattern: string };
export declare function normalizePermissionCatalog(raw: unknown): PermissionCatalog;
export declare function normalizeRoleCatalog(raw: unknown): RoleCatalog;
export declare function findRole(catalog: RoleCatalog | null, roleRef: string): CatalogRole | null;
export declare function statement(input: Partial<PermissionStatement> & { id: string; title: string }): PermissionStatement;
export declare function rulesToStatements(catalog: PermissionCatalog | null): PermissionStatement[];
export declare function roleAccessStatements(role: CatalogRole | null): PermissionStatement[];
export declare function evaluateDeclaredStatements(group: LaunchPermissionGroup | null, values: Record<string, unknown>): PermissionStatement[];
export declare function permissionSheet(input: {
  permissionGroup: LaunchPermissionGroup | null;
  role: CatalogRole | null;
  permissionCatalog: PermissionCatalog | null;
  values?: Record<string, unknown>;
}): PermissionStatement[];
export declare function permissionSummary(sheet: PermissionStatement[]): { allow: number; ask: number; deny: number; info: number };

// ---------------------------------------------------------------------------
// resolve
// ---------------------------------------------------------------------------

export interface LaunchSummary {
  parts: Array<{ id: string; label: string; value: string }>;
  text: string;
  permissionSheet: PermissionStatement[];
  permissionCounts: { allow: number; ask: number; deny: number; info: number };
}

export declare function humanizeValue(field: LaunchField, value: unknown): string;
export declare function summarizeFields(schema: AgentLaunchSchema, values: Record<string, unknown>): LaunchSummary["parts"];
export declare function summarizeLaunch(
  schema: AgentLaunchSchema,
  values: Record<string, unknown>,
  options?: { role?: CatalogRole | null; permissionCatalog?: PermissionCatalog | null },
): LaunchSummary;
export declare function resolveLaunch(
  schema: AgentLaunchSchema,
  values: Record<string, unknown>,
  options?: { role?: CatalogRole | null; permissionCatalog?: PermissionCatalog | null },
): LaunchSummary & { schema: AgentLaunchSchema; values: Record<string, unknown>; valid: boolean; errors: Record<string, string> };

// ---------------------------------------------------------------------------
// component
// ---------------------------------------------------------------------------

export type LaunchFormState = "ready" | "loading" | "error" | "empty" | "disabled";

export interface AgentLaunchFormProps {
  schema: AgentLaunchSchema;
  values?: Record<string, unknown>;
  onValuesChange?: (next: Record<string, unknown>) => void;
  onFieldChange?: (id: string, value: unknown, next: Record<string, unknown>) => void;
  sources?: {
    profiles?: SelectOption[];
    roles?: SelectOption[];
    targets?: SelectOption[];
    models?: SelectOption[];
    backends?: SelectOption[];
    permissionCatalog?: PermissionCatalog;
    roleCatalog?: RoleCatalog;
    roleFieldId?: string;
    resolveRole?: (values: Record<string, unknown>) => CatalogRole | null;
    errorMessage?: string;
    [key: string]: unknown;
  };
  state?: LaunchFormState;
  error?: string | null;
  loadingLabel?: string;
  emptyTitle?: string;
  emptyMessage?: string;
  disabledReason?: string | null;
  busy?: boolean;
  submitLabel?: string;
  busyLabel?: string;
  secondaryLabel?: string | null;
  onSecondary?: () => void;
  onSubmit?: (values: Record<string, unknown>) => void;
  onRetry?: () => void;
  showPermissions?: boolean;
  testId?: string;
  className?: string;
  slots?: Record<string, ReactNode>;
  header?: ReactNode;
}

export declare const AgentLaunchForm: ComponentType<AgentLaunchFormProps>;
export default AgentLaunchForm;

export interface PermissionSheetProps {
  title?: string;
  description?: string | null;
  statements?: PermissionStatement[];
  counts?: { allow: number; ask: number; deny: number; info: number };
  testId?: string;
}
export declare const PermissionSheet: ComponentType<PermissionSheetProps>;
