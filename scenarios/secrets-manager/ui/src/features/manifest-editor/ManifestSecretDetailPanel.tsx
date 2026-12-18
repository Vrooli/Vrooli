import { Key, AlertTriangle, CircleDot, ExternalLink } from "lucide-react";
import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";
import { SelectControl } from "../../components/ui/select-control";
import { Textarea as RclTextarea } from "@vrooli/react-component-library/Textarea/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { Button } from '@vrooli/react-component-library/Button/2';
import { HelpDialog } from "../../components/ui/HelpDialog";
import type { DeploymentManifestSecret } from "../../lib/api";
import type { OverrideFields, PendingOverrideEdit } from "./types";
import { isSecretBlocking, getStrategyColorClass } from "./utils";

interface ManifestSecretDetailPanelProps {
  secret: DeploymentManifestSecret | null;
  isOverridden: boolean;
  isExcluded: boolean;
  pendingEdit?: PendingOverrideEdit;
  isSaving: boolean;
  isDeleting: boolean;
  onUpdatePendingChange: (changes: Partial<OverrideFields>) => void;
  onSave: () => void;
  onReset: () => void;
  onToggleExclude: () => void;
  onOpenInResourcePanel?: () => void;
}

const STRATEGY_OPTIONS = [
  { value: "prompt", label: "Prompt (ask user for value)" },
  { value: "generate", label: "Generate (auto-create at build time)" },
  { value: "strip", label: "Strip (exclude from bundle)" },
  { value: "delegate", label: "Delegate (use cloud provider secret)" }
];

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function ManifestSecretDetailPanel({
  secret,
  isOverridden,
  isExcluded,
  pendingEdit,
  isSaving,
  isDeleting,
  onUpdatePendingChange,
  onSave,
  onReset,
  onToggleExclude,
  onOpenInResourcePanel
}: ManifestSecretDetailPanelProps) {
  if (!secret) {
    return (
      <div className="flex h-full items-center justify-center text-app-foreground/50">
        <div className="text-center">
          <Key className="mx-auto h-10 w-10 opacity-30" />
          <p className="mt-2 text-sm">Select a secret to view details</p>
        </div>
      </div>
    );
  }

  const isBlocking = isSecretBlocking(secret);
  const currentStrategy = pendingEdit?.changes.handling_strategy ?? secret.handling_strategy ?? "";
  const currentFallback = pendingEdit?.changes.fallback_strategy ?? secret.fallback_strategy ?? "";
  const currentRequiresInput = pendingEdit?.changes.requires_user_input ?? secret.requires_user_input ?? false;
  const currentPromptLabel = pendingEdit?.changes.prompt_label ?? secret.prompt?.label ?? "";
  const currentPromptDescription = pendingEdit?.changes.prompt_description ?? secret.prompt?.description ?? "";
  const currentGeneratorTemplate = pendingEdit?.changes.generator_template ?? secret.generator_template ?? null;
  const generatorTemplateStr = currentGeneratorTemplate ? JSON.stringify(currentGeneratorTemplate, null, 2) : "";
  const hasPendingChanges = pendingEdit?.isDirty ?? false;

  const handleGeneratorTemplateChange = (value: string) => {
    if (!value.trim()) {
      onUpdatePendingChange({ generator_template: undefined });
      return;
    }
    try {
      const parsed: unknown = JSON.parse(value);
      if (isRecord(parsed)) {
        onUpdatePendingChange({ generator_template: parsed });
      }
    } catch {
      // Keep the string in state even if invalid JSON - user is still typing
      // We'll validate on save
    }
  };

  return (
    <div className="space-y-4 p-4">
      <div className="flex items-start justify-between">
        <div>
          <div className="flex items-center gap-2">
            <h3 className="font-mono text-sm font-medium text-app-foreground">{secret.secret_key}</h3>
            {isOverridden && (
              <span className="flex items-center gap-1 rounded-full border border-app-accent/30 bg-app-accent/10 px-2 py-0.5 text-[10px] text-app-accent">
                <CircleDot className="h-3 w-3" />
                overridden
              </span>
            )}
            {isExcluded && (
              <span className="rounded-full border border-app-foreground/20 bg-app-foreground/5 px-2 py-0.5 text-[10px] text-app-foreground/50 line-through">
                excluded
              </span>
            )}
          </div>
          <p className="mt-1 text-xs text-app-foreground/60">{secret.resource_name}</p>
        </div>
        <div className="flex gap-1">
          {onOpenInResourcePanel && (
            <Button variant="ghost" size="sm" onClick={onOpenInResourcePanel} className="text-xs gap-1">
              <ExternalLink className="h-3 w-3" />
              Open
            </Button>
          )}
          <Button variant="ghost" size="sm" onClick={onToggleExclude} className="text-xs">
            {isExcluded ? "Include" : "Exclude"}
          </Button>
        </div>
      </div>

      <div className="space-y-3 rounded-xl border border-app-foreground/10 bg-app-foreground/5 p-3">
        <div className="flex items-center justify-between text-xs">
          <span className="text-app-foreground/60">Type</span>
          <span className="text-app-foreground">{secret.secret_type}</span>
        </div>
        <div className="flex items-center justify-between text-xs">
          <span className="text-app-foreground/60">Classification</span>
          <span className={`rounded-full border px-2 py-0.5 ${
            secret.classification === "infrastructure"
              ? "border-app-info/30 bg-app-info/10 text-app-info"
              : secret.classification === "service"
              ? "border-app-accent/30 bg-app-accent/10 text-app-accent"
              : "border-app-warning/30 bg-app-warning/10 text-app-warning"
          }`}>
            {secret.classification}
          </span>
        </div>
        <div className="flex items-center justify-between text-xs">
          <span className="text-app-foreground/60">Required</span>
          <span className={secret.required ? "text-app-warning" : "text-app-foreground/50"}>
            {secret.required ? "Yes" : "No"}
          </span>
        </div>
        {secret.description && (
          <div className="text-xs">
            <span className="text-app-foreground/60">Description</span>
            <p className="mt-1 text-app-foreground/80">{secret.description}</p>
          </div>
        )}
      </div>

      <div className="space-y-3">
        <div className="flex items-center gap-2">
          <h4 className="text-xs uppercase tracking-[0.2em] text-app-foreground/60">Strategy Configuration</h4>
          <HelpDialog title="Handling Strategies">
            <p>Each strategy determines how the secret is handled during deployment:</p>
            <ul className="mt-2 space-y-2">
              <li><strong className="text-app-success">Prompt:</strong> Ask user for value during installation</li>
              <li><strong className="text-app-info">Generate:</strong> Auto-create secure random value at build time</li>
              <li><strong className="text-app-warning">Strip:</strong> Exclude from the deployment bundle entirely</li>
              <li><strong className="text-app-accent">Delegate:</strong> Use cloud provider secret management</li>
            </ul>
          </HelpDialog>
        </div>

        {isBlocking && (
          <div className="flex items-center gap-2 rounded-xl border border-app-warning/30 bg-app-warning/10 px-3 py-2 text-xs text-app-warning">
            <AlertTriangle className="h-4 w-4" />
            <span>No strategy defined - blocking deployment</span>
          </div>
        )}

        <div>
          <label className="text-xs text-app-foreground/60">Handling Strategy</label>
          <SelectControl
            value={currentStrategy}
            onChange={(e) => onUpdatePendingChange({ handling_strategy: e.target.value })}
            className="mt-1 w-full rounded-xl border border-app-foreground/10 bg-app-surface px-3 py-2 text-sm text-app-foreground [&_option]:bg-app-surface [&_option]:text-app-foreground"
          >
            <option value="">Select strategy...</option>
            {STRATEGY_OPTIONS.map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </SelectControl>
        </div>

        <div>
          <label className="text-xs text-app-foreground/60">Fallback Strategy (optional)</label>
          <SelectControl
            value={currentFallback}
            onChange={(e) => onUpdatePendingChange({ fallback_strategy: e.target.value || undefined })}
            className="mt-1 w-full rounded-xl border border-app-foreground/10 bg-app-surface px-3 py-2 text-sm text-app-foreground [&_option]:bg-app-surface [&_option]:text-app-foreground"
          >
            <option value="">None</option>
            {STRATEGY_OPTIONS.filter((opt) => opt.value !== currentStrategy).map((opt) => (
              <option key={opt.value} value={opt.value}>
                {opt.label}
              </option>
            ))}
          </SelectControl>
          <p className="mt-1 text-[10px] text-app-foreground/40">
            Used if the primary strategy fails or is unavailable
          </p>
        </div>

        {currentStrategy === "prompt" && (
          <>
            <div>
              <label className="text-xs text-app-foreground/60">
                Prompt Label <span className="text-app-warning">*</span>
              </label>
              <RclInput
                type="text"
                value={currentPromptLabel}
                onChange={(e) => onUpdatePendingChange({ prompt_label: e.target.value })}
                placeholder="e.g., Database Password"
                className="mt-1 w-full rounded-xl border border-app-foreground/10 bg-app-foreground/5 px-3 py-2 text-sm text-app-foreground"
              />
            </div>
            <div>
              <label className="text-xs text-app-foreground/60">
                Prompt Description <span className="text-app-warning">*</span>
              </label>
              <RclTextarea
                value={currentPromptDescription}
                onChange={(e) => onUpdatePendingChange({ prompt_description: e.target.value })}
                placeholder="Explain what this secret is used for..."
                rows={2}
                className="mt-1 w-full rounded-xl border border-app-foreground/10 bg-app-foreground/5 px-3 py-2 text-sm text-app-foreground"
              />
            </div>
            <div className="flex items-center gap-2">
              <RclCheckbox
                id="requires-input"
                checked={currentRequiresInput}
                onChange={(e) => onUpdatePendingChange({ requires_user_input: e.target.checked })}
                className="h-4 w-4 rounded border-app-foreground/20 bg-app-surface text-app-success"
              />
              <label htmlFor="requires-input" className="text-xs text-app-foreground/80">
                Requires user input (can't be skipped)
              </label>
            </div>
          </>
        )}

        {currentStrategy === "generate" && (
          <div className="space-y-3">
            <div className="rounded-xl border border-app-info/30 bg-app-info/5 px-3 py-2 text-xs text-app-info">
              This secret will be auto-generated at deployment time using a secure random generator.
            </div>
            <div>
              <label className="text-xs text-app-foreground/60">Generator Template (JSON, optional)</label>
              <RclTextarea
                value={generatorTemplateStr}
                onChange={(e) => handleGeneratorTemplateChange(e.target.value)}
                placeholder={'{\n  "type": "alphanumeric",\n  "length": 32\n}'}
                rows={4}
                className="mt-1 w-full rounded-xl border border-app-foreground/10 bg-app-foreground/5 px-3 py-2 font-mono text-xs text-app-foreground"
              />
              <p className="mt-1 text-[10px] text-app-foreground/40">
                Configure generator behavior (type, length, charset, etc.)
              </p>
            </div>
          </div>
        )}

        {currentStrategy === "strip" && (
          <div className="rounded-xl border border-app-warning/30 bg-app-warning/5 px-3 py-2 text-xs text-app-warning">
            This secret will be excluded from the deployment bundle. Ensure the feature doesn't require it.
          </div>
        )}

        {currentStrategy === "delegate" && (
          <div className="rounded-xl border border-app-accent/30 bg-app-accent/5 px-3 py-2 text-xs text-app-accent">
            This secret will be managed by the cloud provider (e.g., AWS Secrets Manager, Vault).
          </div>
        )}

        <div className="flex gap-2 pt-2">
          <Button
            size="sm"
            onClick={onSave}
            disabled={!hasPendingChanges || isSaving || (currentStrategy === "prompt" && (!currentPromptLabel || !currentPromptDescription))}
            className="flex-1"
          >
            {isSaving ? "Saving..." : "Save Override"}
          </Button>
          {isOverridden && (
            <Button
              variant="secondary"
              size="sm"
              onClick={onReset}
              disabled={isDeleting}
              className="text-app-danger hover:text-app-danger"
             style={({ background: "transparent" })}>
              {isDeleting ? "Reverting..." : "Reset to Default"}
            </Button>
          )}
        </div>

        {hasPendingChanges && (
          <p className="text-center text-[10px] text-app-warning/60">
            You have unsaved changes
          </p>
        )}
      </div>

      {secret.tier_strategies && Object.keys(secret.tier_strategies).length > 0 && (
        <div className="space-y-2">
          <h4 className="text-xs uppercase tracking-[0.2em] text-app-foreground/60">Other Tier Strategies</h4>
          <div className="space-y-1 rounded-xl border border-app-foreground/10 bg-app-foreground/5 p-3">
            {Object.entries(secret.tier_strategies).map(([tier, strategy]) => (
              <div key={tier} className="flex items-center justify-between text-xs">
                <span className="text-app-foreground/60">{tier}</span>
                <span className={`rounded-full border px-2 py-0.5 ${getStrategyColorClass(strategy)}`}>
                  {strategy}
                </span>
              </div>
            ))}
          </div>
        </div>
      )}
    </div>
  );
}
