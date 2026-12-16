import { Checkbox as RclCheckbox } from "@vrooli/react-component-library/Checkbox/1";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { DataTable, type DataTableColumn } from "@vrooli/react-component-library/DataTable/1";
import { Input as RclInput } from "@vrooli/react-component-library/Input/1";
import { useState, useMemo } from "react";
import {
  RefreshCw,
  Loader2,
  AlertCircle,
  Plus,
  Eye,
  EyeOff,
  Pencil,
  Trash2,
  Key,
  Copy,
  CheckCircle2,
  AlertTriangle,
  XCircle,
  Info,
} from "lucide-react";
import { useVPSSecrets, type VPSSecretEntry } from "../../../hooks/useVPSSecrets";
import { useExpectedSecrets, type ExpectedSecret } from "../../../hooks/useExpectedSecrets";
import { cn } from "../../../lib/utils";
import { Button } from "../../ui/button-adapter";
import { DeploymentInput } from "../../deployment/FieldControls";
import { Alert } from "@vrooli/react-component-library/Alert/1";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";

interface SecretsTabProps {
  deploymentId: string;
}

export function SecretsTab({ deploymentId }: SecretsTabProps) {
  const {
    secrets,
    metadata,
    isLoading,
    error,
    refetch,
    revealSecret,
    hideSecret,
    getSecretValue,
    isRevealed,
    create,
    update,
    delete: deleteSecret,
    isCreating,
    isUpdating,
    isDeleting,
  } = useVPSSecrets(deploymentId);

  const {
    expectedSecrets,
    summary,
    isLoading: isLoadingExpected,
    error: expectedError,
    refetch: refetchExpected,
  } = useExpectedSecrets(deploymentId);

  // Build a set of configured secret keys for quick lookup
  const configuredKeys = useMemo(
    () => new Set(secrets.map((s) => s.key)),
    [secrets]
  );

  // Compute expected secrets with their configuration status
  const expectedSecretsWithStatus = useMemo(() => {
    return expectedSecrets.map((es) => ({
      ...es,
      configured: configuredKeys.has(es.secret_id),
    }));
  }, [expectedSecrets, configuredKeys]);

  // Find additional secrets (on VPS but not in expected list)
  const expectedKeys = useMemo(
    () => new Set(expectedSecrets.map((es) => es.secret_id)),
    [expectedSecrets]
  );
  const additionalSecrets = useMemo(
    () => secrets.filter((s) => !expectedKeys.has(s.key)),
    [secrets, expectedKeys]
  );

  const [showAddModal, setShowAddModal] = useState(false);
  const [prefillKey, setPrefillKey] = useState<string | null>(null);
  const [showEditModal, setShowEditModal] = useState<string | null>(null);
  const [showDeleteModal, setShowDeleteModal] = useState<string | null>(null);
  const [copiedKey, setCopiedKey] = useState<string | null>(null);
  const [revealingKey, setRevealingKey] = useState<string | null>(null);

  // Form state
  const [newKey, setNewKey] = useState("");
  const [newValue, setNewValue] = useState("");
  const [editValue, setEditValue] = useState("");
  const [deleteConfirmation, setDeleteConfirmation] = useState("");
  const [restartScenario, setRestartScenario] = useState(false);
  const [formError, setFormError] = useState<string | null>(null);

  const resetFormState = () => {
    setNewKey("");
    setNewValue("");
    setEditValue("");
    setDeleteConfirmation("");
    setRestartScenario(false);
    setFormError(null);
    setPrefillKey(null);
  };

  const handleCopy = async (key: string) => {
    try {
      const { value, masked } = getSecretValue(key);
      if (masked) {
        // Need to reveal first
        const revealedValue = await revealSecret(key);
        if (revealedValue) {
          await navigator.clipboard.writeText(revealedValue);
          setCopiedKey(key);
          setTimeout(() => setCopiedKey(null), 2000);
        }
      } else {
        await navigator.clipboard.writeText(value);
        setCopiedKey(key);
        setTimeout(() => setCopiedKey(null), 2000);
      }
    } catch {
      setFormError("Failed to copy to clipboard");
    }
  };

  const handleReveal = async (key: string) => {
    if (isRevealed(key)) {
      hideSecret(key);
    } else {
      setRevealingKey(key);
      try {
        await revealSecret(key);
      } catch {
        setFormError("Failed to reveal secret");
      } finally {
        setRevealingKey(null);
      }
    }
  };

  const handleCreate = async () => {
    setFormError(null);
    if (!newKey.trim()) {
      setFormError("Key is required");
      return;
    }
    if (!/^[A-Z][A-Z0-9_]*$/.test(newKey)) {
      setFormError("Key must be uppercase letters, numbers, and underscores");
      return;
    }
    if (!newValue.trim()) {
      setFormError("Value is required");
      return;
    }

    try {
      await create({ key: newKey, value: newValue, restartScenario });
      setShowAddModal(false);
      resetFormState();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : "Failed to create secret");
    }
  };

  const handleUpdate = async (key: string) => {
    setFormError(null);
    if (!editValue.trim()) {
      setFormError("Value is required");
      return;
    }

    try {
      await update({ key, value: editValue, restartScenario });
      setShowEditModal(null);
      resetFormState();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : "Failed to update secret");
    }
  };

  const handleDelete = async (key: string) => {
    setFormError(null);
    if (deleteConfirmation !== "DELETE") {
      setFormError("Type DELETE to confirm");
      return;
    }

    try {
      await deleteSecret({ key, restartScenario });
      setShowDeleteModal(null);
      resetFormState();
    } catch (err) {
      setFormError(err instanceof Error ? err.message : "Failed to delete secret");
    }
  };

  // Handle adding a new secret with optional pre-filled key
  const openAddModal = (key?: string) => {
    resetFormState();
    if (key) {
      setPrefillKey(key);
      setNewKey(key);
    }
    setShowAddModal(true);
  };

  const handleRefreshAll = () => {
    refetch();
    refetchExpected();
  };

  const secretColumns: DataTableColumn<VPSSecretEntry>[] = [
    {
      id: "key",
      header: "Key",
      accessor: secret => <code className="font-mono text-[color:var(--color-neutral-slate-200)]">{secret.key}</code>,
      className: "font-mono",
    },
    {
      id: "value",
      header: "Value",
      accessor: secret => {
        const { value, masked } = getSecretValue(secret.key);
        return <div className="flex items-center gap-2"><code className={cn("font-mono", masked ? "text-[color:var(--color-neutral-slate-500)]" : "text-[color:var(--color-success-emerald-400)]")}>{value}</code>{isRevealed(secret.key) && <span className="rounded bg-[color:var(--color-success-emerald-500)]/20 px-1.5 py-0.5 text-xs text-[color:var(--color-success-emerald-400)]">Revealed (30s)</span>}</div>;
      },
    },
    {
      id: "actions",
      header: "Actions",
      accessor: secret => {
        const revealed = isRevealed(secret.key);
        return <div className="flex items-center justify-end gap-1">
          <RclButton aria-label={revealed ? "Hide value" : "Reveal value"} title={revealed ? "Hide value" : "Reveal value"} disabled={revealingKey === secret.key} className="p-2" onClick={() => void handleReveal(secret.key)}>{revealingKey === secret.key ? <Loader2 className="h-4 w-4 animate-spin" /> : revealed ? <EyeOff className="h-4 w-4" /> : <Eye className="h-4 w-4" />}</RclButton>
          <RclButton aria-label="Copy value" title="Copy value" className="p-2" onClick={() => void handleCopy(secret.key)}>{copiedKey === secret.key ? <CheckCircle2 className="h-4 w-4 text-[color:var(--color-success-emerald-400)]" /> : <Copy className="h-4 w-4" />}</RclButton>
          <RclButton aria-label="Edit secret" title="Edit secret" className="p-2" onClick={() => { resetFormState(); setShowEditModal(secret.key); }}><Pencil className="h-4 w-4" /></RclButton>
          <RclButton aria-label="Delete secret" title="Delete secret" className="p-2" onClick={() => { resetFormState(); setShowDeleteModal(secret.key); }}><Trash2 className="h-4 w-4" /></RclButton>
        </div>;
      },
      className: "text-right",
    },
  ];

  if (isLoading || isLoadingExpected) {
    return (
      <div className="flex items-center justify-center py-12">
        <Loader2 className="h-8 w-8 animate-spin text-[color:var(--color-primary-blue-400)]" />
      </div>
    );
  }

  if (error) {
    return (
      <div className="p-4 rounded-lg border border-[color:var(--color-danger-red-500)]/30 bg-[color:var(--color-danger-red-500)]/10 text-[color:var(--color-danger-red-400)]">
        <div className="flex items-center gap-2">
          <AlertCircle className="h-5 w-5" />
          <span>Failed to load secrets: {error.message}</span>
        </div>
      </div>
    );
  }

  return (
    <div className="space-y-6">
      {/* Header */}
      <div className="flex items-center justify-between">
        <div>
          <h3 className="text-lg font-medium text-[color:var(--color-contrast-light)]">Deployment Secrets</h3>
          <p className="text-sm text-[color:var(--color-neutral-slate-400)]">
            {summary ? (
              <>
                {summary.configured}/{summary.total} expected secrets configured
                {summary.missing > 0 && summary.required > 0 && (
                  <span className="text-[color:var(--color-warning-amber-400)]"> • {summary.required} required missing</span>
                )}
              </>
            ) : (
              <>
                {secrets.length} secret{secrets.length !== 1 ? "s" : ""} on VPS
              </>
            )}
            {metadata?.last_updated && ` • Last updated ${new Date(metadata.last_updated).toLocaleString()}`}
          </p>
        </div>
        <div className="flex items-center gap-2">
          <Button
            variant="outline"
            size="sm"
            onClick={handleRefreshAll}
          >
            <RefreshCw className="h-4 w-4 mr-2" />
            Refresh
          </Button>
          <Button
            size="sm"
            onClick={() => openAddModal()}
          >
            <Plus className="h-4 w-4 mr-2" />
            Add Secret
          </Button>
        </div>
      </div>

      {/* Expected secrets error */}
      {expectedError && (
        <Alert tone="warning" title="Could not load expected secrets" descriptionAs="div" description={<>
          {expectedError.message}. Showing VPS secrets only.
        </>} />
      )}

      {/* Expected Secrets Section */}
      {expectedSecretsWithStatus.length > 0 && (
        <div className="space-y-3">
          <div className="flex items-center gap-2">
            <h4 className="text-sm font-medium text-[color:var(--color-neutral-slate-300)]">Expected Secrets</h4>
            <span className="text-xs text-[color:var(--color-neutral-slate-500)]">
              from service.json
            </span>
          </div>
          <div className="space-y-2">
            {expectedSecretsWithStatus.map((secret) => (
              <ExpectedSecretRow
                key={secret.secret_id}
                secret={secret}
                onAdd={() => openAddModal(secret.secret_id)}
                onEdit={() => {
                  resetFormState();
                  setShowEditModal(secret.secret_id);
                }}
                isConfigured={secret.configured}
              />
            ))}
          </div>
        </div>
      )}

      {/* Info alert */}
      <Alert tone="info" title="Secrets are stored on the VPS" descriptionAs="div" description={<>
        Changes here directly modify <code className="text-[color:var(--color-primary-blue-300)]">~/.vrooli/secrets.json</code> on the deployed server.
        Some secrets may require a scenario restart to take effect.
      </>} />

      {/* Configured Secrets table */}
      {expectedSecretsWithStatus.length > 0 && (
        <div className="flex items-center gap-2 mt-2">
          <h4 className="text-sm font-medium text-[color:var(--color-neutral-slate-300)]">
            {additionalSecrets.length > 0 ? "All VPS Secrets" : "Configured Secrets"}
          </h4>
          <span className="text-xs text-[color:var(--color-neutral-slate-500)]">
            on VPS
          </span>
        </div>
      )}
      {secrets.length === 0 ? (
        <div className="p-8 text-center border border-[color:var(--color-contrast-light)]/10 rounded-lg bg-[color:var(--color-neutral-slate-900)]/50">
          <Key className="h-12 w-12 text-[color:var(--color-neutral-slate-500)] mx-auto mb-3" />
          <h4 className="font-medium text-[color:var(--color-neutral-slate-200)]">No secrets configured</h4>
          <p className="text-sm text-[color:var(--color-neutral-slate-400)] mt-1">
            {expectedSecretsWithStatus.length > 0
              ? "Use the 'Add' buttons above to configure expected secrets"
              : "Click 'Add Secret' to create your first secret"}
          </p>
        </div>
      ) : (
        <div className="border border-[color:var(--color-contrast-light)]/10 rounded-lg overflow-hidden">
          <DataTable rows={secrets} columns={secretColumns} getRowKey={secret => secret.key} caption="Configured VPS secrets" hideQueryControls hideDensityControl tableTestId="deployment-secrets-table" defaultDensity="compact" />
        </div>
      )}

      {/* Add Modal */}
      {showAddModal && (() => {
        // Find expected secret info if adding from expected secrets
        const expectedInfo = prefillKey
          ? expectedSecrets.find((es) => es.secret_id === prefillKey)
          : null;

        return (
          <ResponsiveDialog open size="sm" contentPadding="comfortable" closeLabel="Close dialog"
            title={prefillKey ? `Add ${prefillKey}` : "Add Secret"}
            onClose={() => {
              setShowAddModal(false);
              setPrefillKey(null);
              resetFormState();
            }}
          >
            <div className="space-y-4">
              {formError && (
                <Alert tone="danger" title="Error" descriptionAs="div" description={<>
                  {formError}
                </>} />
              )}

              {/* Show expected secret info when pre-filling */}
              {expectedInfo && (
                <div className="p-3 rounded-lg border border-[color:var(--color-primary-blue-500)]/30 bg-[color:var(--color-primary-blue-500)]/10">
                  <div className="flex items-start gap-2">
                    <Info className="h-4 w-4 text-[color:var(--color-primary-blue-400)] mt-0.5 flex-shrink-0" />
                    <div className="text-sm">
                      {expectedInfo.label && (
                        <p className="font-medium text-[color:var(--color-primary-blue-300)]">{expectedInfo.label}</p>
                      )}
                      {expectedInfo.description && (
                        <p className="text-[color:var(--color-primary-blue-200)]/80 mt-0.5">{expectedInfo.description}</p>
                      )}
                      {expectedInfo.default_hint && (
                        <p className="text-[color:var(--color-primary-blue-200)]/60 mt-1 text-xs">{expectedInfo.default_hint}</p>
                      )}
                    </div>
                  </div>
                </div>
              )}

              <div className="space-y-2">
                <label className="text-sm font-medium text-[color:var(--color-neutral-slate-300)]">Key</label>
                <DeploymentInput
                  value={newKey}
                  onChange={(e) => setNewKey(e.target.value.toUpperCase())}
                  placeholder="MY_API_KEY"
                  className="font-mono uppercase"
                  disabled={!!prefillKey}
                />
                {!prefillKey && (
                  <p className="text-xs text-[color:var(--color-neutral-slate-500)]">
                    Uppercase letters, numbers, and underscores only
                  </p>
                )}
              </div>

              <div className="space-y-2">
                <label className="text-sm font-medium text-[color:var(--color-neutral-slate-300)]">Value</label>
                <DeploymentInput
                  type="password"
                  value={newValue}
                  onChange={(e) => setNewValue(e.target.value)}
                  placeholder="Enter secret value..."
                  className="font-mono"
                  autoFocus={!!prefillKey}
                />
              </div>

              <RestartCheckbox
                checked={restartScenario}
                onChange={setRestartScenario}
              />

              <div className="flex justify-end gap-3 pt-2">
                <Button
                  variant="outline"
                  onClick={() => {
                    setShowAddModal(false);
                    setPrefillKey(null);
                    resetFormState();
                  }}
                >
                  Cancel
                </Button>
                <Button onClick={handleCreate} disabled={isCreating}>
                  {isCreating && <Loader2 className="h-4 w-4 mr-2 animate-spin" />}
                  Add Secret
                </Button>
              </div>
            </div>
          </ResponsiveDialog>
        );
      })()}

      {/* Edit Modal */}
      {showEditModal && (
        <ResponsiveDialog open size="sm" contentPadding="comfortable" closeLabel="Close dialog"
          title={`Edit ${showEditModal}`}
          onClose={() => {
            setShowEditModal(null);
            resetFormState();
          }}
        >
          <div className="space-y-4">
            {formError && (
              <Alert tone="danger" title="Error" descriptionAs="div" description={<>
                {formError}
              </>} />
            )}

            <div className="space-y-2">
              <label className="text-sm font-medium text-[color:var(--color-neutral-slate-300)]">New Value</label>
              <DeploymentInput
                type="password"
                value={editValue}
                onChange={(e) => setEditValue(e.target.value)}
                placeholder="Enter new value..."
                className="font-mono"
              />
            </div>

            <RestartCheckbox
              checked={restartScenario}
              onChange={setRestartScenario}
            />

            <div className="flex justify-end gap-3 pt-2">
              <Button
                variant="outline"
                onClick={() => {
                  setShowEditModal(null);
                  resetFormState();
                }}
              >
                Cancel
              </Button>
              <Button onClick={() => handleUpdate(showEditModal)} disabled={isUpdating}>
                {isUpdating && <Loader2 className="h-4 w-4 mr-2 animate-spin" />}
                Update Secret
              </Button>
            </div>
          </div>
        </ResponsiveDialog>
      )}

      {/* Delete Modal */}
      {showDeleteModal && (
        <ResponsiveDialog open size="sm" contentPadding="comfortable" closeLabel="Close dialog"
          title={`Delete ${showDeleteModal}`}
          onClose={() => {
            setShowDeleteModal(null);
            resetFormState();
          }}
        >
          <div className="space-y-4">
            {formError && (
              <Alert tone="danger" title="Error" descriptionAs="div" description={<>
                {formError}
              </>} />
            )}

            <Alert tone="danger" title="Warning" descriptionAs="div" description={<>
              This action cannot be undone. The secret will be permanently removed from the VPS.
            </>} />

            <div className="space-y-2">
              <label className="text-sm font-medium text-[color:var(--color-neutral-slate-300)]">
                Type <code className="text-[color:var(--color-danger-red-400)]">DELETE</code> to confirm
              </label>
              <DeploymentInput
                value={deleteConfirmation}
                onChange={(e) => setDeleteConfirmation(e.target.value)}
                placeholder="DELETE"
                className="font-mono"
              />
            </div>

            <RestartCheckbox
              checked={restartScenario}
              onChange={setRestartScenario}
            />

            <div className="flex justify-end gap-3 pt-2">
              <Button
                variant="outline"
                onClick={() => {
                  setShowDeleteModal(null);
                  resetFormState();
                }}
              >
                Cancel
              </Button>
              <Button
                variant="destructive"
                onClick={() => handleDelete(showDeleteModal)}
                disabled={isDeleting || deleteConfirmation !== "DELETE"}
              >
                {isDeleting && <Loader2 className="h-4 w-4 mr-2 animate-spin" />}
                Delete Secret
              </Button>
            </div>
          </div>
        </ResponsiveDialog>
      )}
    </div>
  );
}

// Restart checkbox component
function RestartCheckbox({
  checked,
  onChange,
}: {
  checked: boolean;
  onChange: (checked: boolean) => void;
}) {
  return (
    <div className="flex items-start gap-3 p-3 rounded-lg border border-[color:var(--color-contrast-light)]/10 bg-[color:var(--color-neutral-slate-800)]/50">
      <RclCheckbox
        id="restart-scenario"
        checked={checked}
        onChange={(e) => onChange(e.target.checked)}
        className="mt-0.5 h-4 w-4 rounded border-[color:var(--color-contrast-light)]/20 bg-[color:var(--color-neutral-slate-700)] text-[color:var(--color-primary-blue-500)] focus:ring-[color:var(--color-primary-blue-500)]"
      />
      <label htmlFor="restart-scenario" className="text-sm">
        <span className="font-medium text-[color:var(--color-neutral-slate-200)]">Restart scenario after saving</span>
        <p className="text-[color:var(--color-neutral-slate-400)] mt-0.5">
          Some secrets require a restart to take effect (e.g., database passwords, API keys)
        </p>
      </label>
    </div>
  );
}

// Expected secret row component with status indicator
function ExpectedSecretRow({
  secret,
  onAdd,
  onEdit,
  isConfigured,
}: {
  secret: ExpectedSecret & { configured: boolean };
  onAdd: () => void;
  onEdit: () => void;
  isConfigured: boolean;
}) {
  // Determine status: configured, optional-missing, required-missing
  const getStatus = () => {
    if (isConfigured) {
      return { icon: CheckCircle2, color: "text-[color:var(--color-success-emerald-400)]", bg: "bg-[color:var(--color-success-emerald-500)]/10", border: "border-[color:var(--color-success-emerald-500)]/30" };
    }
    if (!secret.required) {
      return { icon: AlertTriangle, color: "text-[color:var(--color-warning-amber-400)]", bg: "bg-[color:var(--color-warning-amber-500)]/10", border: "border-[color:var(--color-warning-amber-500)]/30" };
    }
    return { icon: XCircle, color: "text-[color:var(--color-danger-red-400)]", bg: "bg-[color:var(--color-danger-red-500)]/10", border: "border-[color:var(--color-danger-red-500)]/30" };
  };

  const status = getStatus();
  const StatusIcon = status.icon;

  // Classification badge colors
  const classificationColors: Record<string, string> = {
    infrastructure: "bg-[color:var(--color-accent-purple-500)]/20 text-[color:var(--color-accent-purple-300)]",
    service: "bg-[color:var(--color-primary-blue-500)]/20 text-[color:var(--color-primary-blue-300)]",
    user: "bg-[color:var(--color-success-green-500)]/20 text-[color:var(--color-success-green-300)]",
  };

  return (
    <div className={cn(
      "flex items-start gap-3 p-3 rounded-lg border",
      status.bg,
      status.border
    )}>
      {/* Status icon */}
      <StatusIcon className={cn("h-5 w-5 mt-0.5 flex-shrink-0", status.color)} />

      {/* Content */}
      <div className="flex-1 min-w-0">
        <div className="flex items-center gap-2 flex-wrap">
          <code className="text-sm font-mono font-medium text-[color:var(--color-neutral-slate-200)]">
            {secret.secret_id}
          </code>
          {secret.label && (
            <span className="text-sm text-[color:var(--color-neutral-slate-400)]">
              ({secret.label})
            </span>
          )}
          {secret.classification && (
            <span className={cn(
              "text-xs px-1.5 py-0.5 rounded",
              classificationColors[secret.classification] || "bg-[color:var(--color-neutral-slate-500)]/20 text-[color:var(--color-neutral-slate-300)]"
            )}>
              {secret.classification}
            </span>
          )}
          {!secret.required && (
            <span className="text-xs px-1.5 py-0.5 rounded bg-[color:var(--color-neutral-slate-500)]/20 text-[color:var(--color-neutral-slate-400)]">
              optional
            </span>
          )}
        </div>
        {secret.description && (
          <p className="text-sm text-[color:var(--color-neutral-slate-400)] mt-1">
            {secret.description}
          </p>
        )}
        {secret.default_hint && !isConfigured && (
          <p className="text-xs text-[color:var(--color-neutral-slate-500)] mt-1 flex items-center gap-1">
            <Info className="h-3 w-3" />
            {secret.default_hint}
          </p>
        )}
      </div>

      {/* Action button */}
      <div className="flex-shrink-0">
        {isConfigured ? (
          <Button
            variant="outline"
            size="sm"
            onClick={onEdit}
            className="h-8"
          >
            <Pencil className="h-3.5 w-3.5 mr-1.5" />
            Edit
          </Button>
        ) : (
          <Button
            size="sm"
            onClick={onAdd}
            className="h-8"
          >
            <Plus className="h-3.5 w-3.5 mr-1.5" />
            Add
          </Button>
        )}
      </div>
    </div>
  );
}
