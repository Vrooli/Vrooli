import { ApiError } from "../lib/apiErrors";
import { useState, useMemo, useCallback, useRef, useEffect } from "react";
import { websiteSetup, checkWebsiteManifest } from "./websiteSetup";
import { getInjectedConfig } from "@vrooli/api-base";
import {
  validateManifest,
  initManifest,
  buildBundle,
  runPreflight as runPreflightApi,
  createDeployment,
  getDeployment,
  findInProgressDeployment,
  fetchSecretsManifest,
  type ValidationIssue,
  type BundleArtifact,
  type PreflightCheck,
  type SSHConnectionStatus,
  type SecretsManifest,
  type ProvidedSecrets,
} from "../lib/api";
import {
  type CustomSecret,
  isValidSecretKey,
  isReservedKey,
} from "../types/secrets";
import {
  type DeploymentManifest,
  DEFAULT_MANIFEST_JSON,
  WIZARD_STEPS,
} from "../types/deployment";

const MAX_HISTORY_SIZE = 50;

function draftKey(setup: ReturnType<typeof websiteSetup>) {
  return setup
    ? "scenario-to-cloud:deployment:" + setup.environment + ":" + setup.domain
    : "scenario-to-cloud:deployment";
}
const REQUIRE_SSH_SUCCESS_FOR_MANIFEST =
  getInjectedConfig()?.REQUIRE_SSH_SUCCESS_FOR_MANIFEST === "true";

type SavedDeployment = {
  manifestJson: string;
  currentStep: number;
  timestamp: number;
  sshKeyPath?: string | null;
  deploymentId?: string | null;
  deploymentStatus?: WizardDeploymentStatus | null;
};

/**
 * review: the deployment record exists and the compiled plan is being
 * reviewed; deploying: a durable operation was admitted and is attached.
 */
export type WizardDeploymentStatus = "idle" | "review" | "deploying" | "success" | "failed";

function loadSavedDeployment(key: string): SavedDeployment | null {
  try {
    const saved = localStorage.getItem(key);
    if (saved) {
      const draft = JSON.parse(saved) as SavedDeployment | null;
      if (typeof draft?.manifestJson === "string" && Number.isInteger(draft.currentStep) && WIZARD_STEPS[draft.currentStep]) return draft;
    }
  } catch {
    // Ignore parse errors
  }
  return null;
}

function writeDeployment(key: string, data: SavedDeployment): void {
  try {
    localStorage.setItem(key, JSON.stringify(data));
  } catch {
    // Ignore storage errors
  }
}

function removeDeployment(key: string): void {
  try {
    localStorage.removeItem(key);
  } catch {
    // Ignore storage errors
  }
}

export function useDeployment() {
  const setup = useMemo(() => websiteSetup(window.location.hash), []);
  const key = draftKey(setup);
  const saved = useMemo(() => loadSavedDeployment(key), [key]);
  const saveDeployment = useCallback((data: SavedDeployment) => writeDeployment(key, data), [key]);
  const clearSavedDeployment = useCallback(() => removeDeployment(key), [key]);
  const [setupError, setSetupError] = useState("");
  const [starting, setStarting] = useState(!!setup && !saved?.manifestJson);

  // Wizard navigation
  const [currentStepIndex, setCurrentStepIndex] = useState(saved?.currentStep ?? 0);

  // Manifest state
  const [manifestJson, setManifestJson] = useState(saved?.manifestJson ?? DEFAULT_MANIFEST_JSON);
  const [defaultManifestJson, setDefaultManifestJson] = useState(DEFAULT_MANIFEST_JSON);

  // Validation state
  const [validatedWebsite, setValidatedWebsite] = useState<DeploymentManifest>();
  const [validationIssues, setValidationIssues] = useState<ValidationIssue[] | null>(null);
  const [validationError, setValidationError] = useState<string | null>(null);
  const [isValidating, setIsValidating] = useState(false);
  const [normalizedManifest, setNormalizedManifest] = useState<DeploymentManifest | null>(null);

  // Bundle state
  const [bundleArtifact, setBundleArtifactRaw] = useState<BundleArtifact | null>(null);
  const [bundleError, setBundleError] = useState<string | null>(null);
  const [isBuildingBundle, setIsBuildingBundle] = useState(false);

  // Preflight state
  const [preflightPassed, setPreflightPassed] = useState<boolean | null>(null);
  const [preflightChecks, setPreflightChecks] = useState<PreflightCheck[] | null>(null);
  const [preflightError, setPreflightError] = useState<string | null>(null);
  const [isRunningPreflight, setIsRunningPreflight] = useState(false);
  const [preflightOverride, setPreflightOverride] = useState(false);

  // Deploy state - initialize from saved state if available
  const [deploymentStatus, setDeploymentStatus] = useState<WizardDeploymentStatus>(saved?.deploymentStatus ?? "idle");
  const [deploymentError, setDeploymentError] = useState<string | null>(null);
  const [deploymentId, setDeploymentId] = useState<string | null>(saved?.deploymentId ?? null);
  const [isReconnecting, setIsReconnecting] = useState(false);

  // SSH state
  const [sshKeyPath, setSSHKeyPath] = useState<string | null>(saved?.sshKeyPath ?? null);
  const [sshConnectionStatus, setSSHConnectionStatus] = useState<SSHConnectionStatus>("untested");

  // Secrets state
  const [secretsManifest, setSecretsManifest] = useState<SecretsManifest | null>(null);
  const [secretsError, setSecretsError] = useState<string | null>(null);
  const [isFetchingSecrets, setIsFetchingSecrets] = useState(false);
  const [secretsFetched, setSecretsFetched] = useState(false); // Track if fetch was attempted
  const [providedSecrets, setProvidedSecrets] = useState<ProvidedSecrets>({});

  // Custom secrets state (manually added secrets not detected by secrets-manager)
  const [customSecrets, setCustomSecrets] = useState<CustomSecret[]>([]);

  // Undo/redo history
  const historyRef = useRef<string[]>([]);
  const futureRef = useRef<string[]>([]);
  const isUndoRedoRef = useRef(false);

  // Parse manifest
  const parsedManifest = useMemo((): { ok: true; value: DeploymentManifest } | { ok: false; error: string } => {
    try {
      const value = JSON.parse(manifestJson) as DeploymentManifest;
      return { ok: true, value };
    } catch (e) {
      return { ok: false, error: e instanceof Error ? e.message : String(e) };
    }
  }, [manifestJson]);

  const currentStep = WIZARD_STEPS[currentStepIndex];
  if (!currentStep) {
    throw new Error(`Invalid wizard step index: ${currentStepIndex}`);
  }

  // Initialize default manifest from API contract.
  useEffect(() => {
    if (saved?.manifestJson && !setup) return;

    let cancelled = false;
    async function bootstrapManifest(): Promise<void> {
      try {
        const res = setup
          ? await initManifest({ scenario_id: setup.scenario_id, domain: setup.domain })
          : await initManifest();
        if (cancelled) return;
        if (!res.manifest || typeof res.manifest !== "object") throw new Error("Missing manifest");
        const initial = setup ? { ...res.manifest, environment: setup.environment } : res.manifest;
        checkWebsiteManifest(setup, initial as DeploymentManifest);
        const json = JSON.stringify(initial, null, 2);
        setDefaultManifestJson(json);
        setManifestJson((prev) => (prev === DEFAULT_MANIFEST_JSON ? json : prev));
      } catch (error) {
        if (cancelled || !setup) return;
        if (error instanceof ApiError && error.status === 401) {
          setSetupError("Sign in to Scenario to Cloud in your Vrooli workspace, then try again.");
        } else if (error instanceof ApiError && error.status === 403) {
          setSetupError("Your account needs permission to prepare websites in Scenario to Cloud.");
        } else if (!saved?.manifestJson) {
          setSetupError("Couldn’t prepare this website. Check the cloud service and selected domain.");
        }
      } finally {
        if (!cancelled) setStarting(false);
      }
    }

    void bootstrapManifest();
    return () => {
      cancelled = true;
    };
  }, [saved?.manifestJson, setup]);

  // Wrapper to reset deployment state when bundle changes
  const setBundleArtifact = useCallback((artifact: BundleArtifact | null) => {
    setBundleArtifactRaw(artifact);
    // Reset deployment state when a new bundle is selected
    // This ensures "Retry Deployment" uses the new bundle
    if (artifact !== null) {
      setDeploymentStatus("idle");
      setDeploymentError(null);
      setDeploymentId(null);
    }
  }, []);

  // Reconnection logic: Check for in-progress deployment on mount
  useEffect(() => {
    const checkForInProgressDeployment = async () => {
      // Case 1: Same-device refresh - we have a saved deploymentId
      if (saved?.deploymentId && saved?.deploymentStatus === "deploying") {
        setIsReconnecting(true);
        try {
          const res = await getDeployment(saved.deploymentId);
          const status = res.deployment.status;

          if (status === "setup_running" || status === "deploying") {
            // Still in progress - state already initialized from saved, just verify
            setDeploymentId(saved.deploymentId);
            setDeploymentStatus("deploying");
            // Navigate to deploy step if not already there
            if (currentStepIndex !== 3) {
              setCurrentStepIndex(3);
            }
          } else if (status === "deployed") {
            // Completed successfully
            setDeploymentStatus("success");
            setDeploymentId(saved.deploymentId);
          } else if (status === "failed" || status === "stopped") {
            // Failed or stopped
            setDeploymentStatus("failed");
            setDeploymentId(saved.deploymentId);
            setDeploymentError(res.deployment.error_message ?? "Deployment failed");
          }
        } catch {
          // Deployment no longer exists - clear saved state
          clearSavedDeployment();
          setDeploymentId(null);
          setDeploymentStatus("idle");
        } finally {
          setIsReconnecting(false);
        }
        return;
      }

      // Case 2: Cross-device - check if there's an in-progress deployment for this scenario
      if (!setup && saved?.manifestJson && !saved?.deploymentId) {
        try {
          const manifest = JSON.parse(saved.manifestJson) as DeploymentManifest;
          const scenarioId = manifest.scenario?.id;
          if (scenarioId) {
            const inProgress = await findInProgressDeployment(scenarioId);
            if (inProgress) {
              // Found an in-progress deployment - resume it
              setDeploymentId(inProgress.id);
              setDeploymentStatus("deploying");
              setCurrentStepIndex(3); // Navigate to deploy step
              // Save the discovered deployment to localStorage
              saveDeployment({
                manifestJson: saved.manifestJson,
                currentStep: 3,
                timestamp: Date.now(),
                sshKeyPath: saved.sshKeyPath,
                deploymentId: inProgress.id,
                deploymentStatus: "deploying",
              });
            }
          }
        } catch {
          // Ignore errors during cross-device detection
        }
      }
    };

    checkForInProgressDeployment();
    // Only run on mount
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // Save on manifest/step change (with undo history tracking)
  // Accepts either a string or a functional update (prev => newValue)
  const updateManifestJson = useCallback((jsonOrUpdater: string | ((prev: string) => string)) => {
    // Use functional update to ensure we always have the latest state
    // This is critical for async operations that may complete after other state changes
    setManifestJson(prevManifest => {
      const newJson = typeof jsonOrUpdater === "function" ? jsonOrUpdater(prevManifest) : jsonOrUpdater;

      // Skip history tracking during undo/redo operations
      if (!isUndoRedoRef.current) {
        // Push current state to history before changing
        historyRef.current = [...historyRef.current, prevManifest].slice(-MAX_HISTORY_SIZE);
        // Clear future on new change
        futureRef.current = [];
      }
      isUndoRedoRef.current = false;

      // Save to localStorage (async, doesn't affect return value)
      saveDeployment({
        manifestJson: newJson,
        currentStep: currentStepIndex,
        timestamp: Date.now(),
        sshKeyPath,
        deploymentId,
        deploymentStatus,
      });

      return newJson;
    });
  }, [currentStepIndex, sshKeyPath, deploymentId, deploymentStatus, saveDeployment]);

  // Undo last manifest change
  const undo = useCallback(() => {
    if (historyRef.current.length === 0) return;

    const previousState = historyRef.current[historyRef.current.length - 1];
    if (previousState === undefined) return;
    historyRef.current = historyRef.current.slice(0, -1);
    futureRef.current = [manifestJson, ...futureRef.current];

    isUndoRedoRef.current = true;
    setManifestJson(previousState);
    saveDeployment({
      manifestJson: previousState,
      currentStep: currentStepIndex,
      timestamp: Date.now(),
      sshKeyPath,
      deploymentId,
      deploymentStatus,
    });
  }, [manifestJson, currentStepIndex, sshKeyPath, deploymentId, deploymentStatus, saveDeployment]);

  // Redo last undone change
  const redo = useCallback(() => {
    if (futureRef.current.length === 0) return;

    const nextState = futureRef.current[0];
    if (nextState === undefined) return;
    futureRef.current = futureRef.current.slice(1);
    historyRef.current = [...historyRef.current, manifestJson];

    isUndoRedoRef.current = true;
    setManifestJson(nextState);
    saveDeployment({
      manifestJson: nextState,
      currentStep: currentStepIndex,
      timestamp: Date.now(),
      sshKeyPath,
      deploymentId,
      deploymentStatus,
    });
  }, [manifestJson, currentStepIndex, sshKeyPath, deploymentId, deploymentStatus, saveDeployment]);

  // Check if undo/redo is available (for UI state)
  const canUndo = historyRef.current.length > 0;
  const canRedo = futureRef.current.length > 0;

  // Navigation
  const goToStep = useCallback((index: number) => {
    if (index >= 0 && index < WIZARD_STEPS.length) {
      setCurrentStepIndex(index);
      saveDeployment({
        manifestJson,
        currentStep: index,
        timestamp: Date.now(),
        sshKeyPath,
        deploymentId,
        deploymentStatus,
      });
    }
  }, [manifestJson, sshKeyPath, deploymentId, deploymentStatus, saveDeployment]);

  // Update SSH key path with persistence
  const updateSSHKeyPath = useCallback((keyPath: string | null) => {
    setSSHKeyPath(keyPath);
    setSSHConnectionStatus("untested"); // Reset connection status when key changes
    saveDeployment({
      manifestJson,
      currentStep: currentStepIndex,
      timestamp: Date.now(),
      sshKeyPath: keyPath,
      deploymentId,
      deploymentStatus,
    });
  }, [manifestJson, currentStepIndex, deploymentId, deploymentStatus, saveDeployment]);

  const goNext = useCallback(() => {
    goToStep(currentStepIndex + 1);
  }, [currentStepIndex, goToStep]);

  const goBack = useCallback(() => {
    goToStep(currentStepIndex - 1);
  }, [currentStepIndex, goToStep]);

  // Actions
  const validate = useCallback(async () => {
    setValidationError(null);
    setValidationIssues(null);
    setNormalizedManifest(null);
    setIsValidating(true);

    try {
      if (!parsedManifest.ok) {
        throw new Error(`Invalid JSON: ${parsedManifest.error}`);
      }
      checkWebsiteManifest(setup, parsedManifest.value);
      const res = await validateManifest(parsedManifest.value);
      if (setup) setValidatedWebsite(res.valid ? parsedManifest.value : undefined);
      setValidationIssues(res.issues ?? []);
      // Store the normalized manifest for auto-fix functionality
      if (res.manifest) {
        setNormalizedManifest(res.manifest as DeploymentManifest);
      }
    } catch (e) {
      setValidationError(e instanceof Error ? e.message : String(e));
    } finally {
      setIsValidating(false);
    }
  }, [parsedManifest, setup]);

  // Apply all auto-fixes by replacing manifest with normalized version
  const applyAllFixes = useCallback(() => {
    if (normalizedManifest) {
      const json = JSON.stringify(normalizedManifest, null, 2);
      setManifestJson(json);
      saveDeployment({
        manifestJson: json,
        currentStep: currentStepIndex,
        timestamp: Date.now(),
        sshKeyPath,
        deploymentId,
        deploymentStatus,
      });
      // Clear validation state to trigger re-validation
      setValidationIssues(null);
      setNormalizedManifest(null);
    }
  }, [normalizedManifest, currentStepIndex, sshKeyPath, deploymentId, deploymentStatus, saveDeployment]);

  const build = useCallback(async () => {
    setBundleArtifact(null);
    setBundleError(null);
    setIsBuildingBundle(true);

    try {
      if (!parsedManifest.ok) {
        throw new Error(`Invalid JSON: ${parsedManifest.error}`);
      }
      checkWebsiteManifest(setup, parsedManifest.value);
      const res = await buildBundle(parsedManifest.value);
      setBundleArtifact(res.artifact);
    } catch (e) {
      setBundleError(e instanceof Error ? e.message : String(e));
    } finally {
      setIsBuildingBundle(false);
    }
  }, [parsedManifest, setup, setBundleArtifact]);

  const runPreflight = useCallback(async () => {
    setPreflightPassed(null);
    setPreflightChecks(null);
    setPreflightError(null);
    setPreflightOverride(false); // Reset override when re-running checks
    setIsRunningPreflight(true);

    try {
      if (!parsedManifest.ok) {
        throw new Error(`Invalid JSON: ${parsedManifest.error}`);
      }
      checkWebsiteManifest(setup, parsedManifest.value);
      const res = await runPreflightApi(parsedManifest.value);
      setPreflightChecks(res.checks);
      setPreflightPassed(res.ok);
    } catch (e) {
      setPreflightError(e instanceof Error ? e.message : String(e));
      setPreflightPassed(false);
    } finally {
      setIsRunningPreflight(false);
    }
  }, [parsedManifest, setup]);

  // Fetch secrets requirements for the current scenario
  const fetchSecrets = useCallback(async () => {
    if (!parsedManifest.ok) return;
    const scenarioId = parsedManifest.value.scenario?.id;
    if (!scenarioId) {
      setSecretsError("No scenario selected");
      setSecretsFetched(true);
      return;
    }

    setIsFetchingSecrets(true);
    setSecretsError(null);

    try {
      checkWebsiteManifest(setup, parsedManifest.value);
      const res = await fetchSecretsManifest(
        scenarioId,
        "tier-4-saas", // Cloud deployments use tier-4
        parsedManifest.value.dependencies?.resources
      );
      setSecretsManifest(res.secrets);
    } catch (e) {
      setSecretsError(e instanceof Error ? e.message : String(e));
    } finally {
      setIsFetchingSecrets(false);
      setSecretsFetched(true);
    }
  }, [parsedManifest, setup]);

  // Update a single provided secret
  const updateProvidedSecret = useCallback((key: string, value: string) => {
    setProvidedSecrets(prev => ({ ...prev, [key]: value }));
  }, []);

  // Custom secrets management
  const addCustomSecret = useCallback(() => {
    const id = `custom-${Date.now()}-${Math.random().toString(36).slice(2, 7)}`;
    setCustomSecrets(prev => [...prev, { id, key: "", value: "", description: "" }]);
  }, []);

  const removeCustomSecret = useCallback((id: string) => {
    setCustomSecrets(prev => prev.filter(s => s.id !== id));
  }, []);

  const updateCustomSecret = useCallback((id: string, field: keyof Omit<CustomSecret, "id">, value: string) => {
    setCustomSecrets(prev => prev.map(s =>
      s.id === id ? { ...s, [field]: value } : s
    ));
  }, []);

  // Validate all custom secrets
  const customSecretsValidation = useMemo(() => {
    const errors: Record<string, string> = {};
    const keys = new Set<string>();

    // Also collect keys from auto-detected secrets
    const autoDetectedKeys = new Set(
      secretsManifest?.bundle_secrets.map(s => s.target.name || s.id) ?? []
    );

    for (const secret of customSecrets) {
      if (!secret.key.trim()) {
        errors[secret.id] = "Key is required";
      } else if (!isValidSecretKey(secret.key)) {
        errors[secret.id] = "Key must be uppercase letters, numbers, and underscores (e.g., MY_API_KEY)";
      } else if (isReservedKey(secret.key)) {
        errors[secret.id] = "This key prefix is reserved";
      } else if (keys.has(secret.key)) {
        errors[secret.id] = "Duplicate key";
      } else if (autoDetectedKeys.has(secret.key)) {
        errors[secret.id] = "This key conflicts with an auto-detected secret";
      } else if (!secret.value.trim()) {
        errors[secret.id] = "Value is required";
      }
      keys.add(secret.key);
    }

    return {
      errors,
      isValid: Object.keys(errors).length === 0,
    };
  }, [customSecrets, secretsManifest]);

  // Merge custom secrets into provided secrets for deployment
  const mergedProvidedSecrets = useMemo((): ProvidedSecrets => {
    const merged = { ...providedSecrets };
    for (const secret of customSecrets) {
      if (secret.key.trim() && secret.value.trim()) {
        merged[secret.key] = secret.value;
      }
    }
    return merged;
  }, [providedSecrets, customSecrets]);

  // Step 1 of the reviewed path: create (or reuse) the deployment record with
  // the bundle and provided secrets, then hand over to the plan review. The
  // plan is compiled and applied by the deploy step through the console
  // (POST /plan, POST /plan/apply); this hook never executes anything.
  const deploy = useCallback(async () => {
    setDeploymentError(null);
    try {
      if (!parsedManifest.ok) {
        throw new Error(`Invalid manifest: ${parsedManifest.error}`);
      }
      checkWebsiteManifest(setup, parsedManifest.value);
      const createRes = await createDeployment(parsedManifest.value, {
        bundlePath: bundleArtifact?.path,
        bundleSha256: bundleArtifact?.sha256,
        bundleSizeBytes: bundleArtifact?.size_bytes,
        providedSecrets: mergedProvidedSecrets,
      });
      const newDeploymentId = createRes.deployment.id;
      setDeploymentId(newDeploymentId);
      setDeploymentStatus("review");
      saveDeployment({
        manifestJson,
        currentStep: currentStepIndex,
        timestamp: Date.now(),
        sshKeyPath,
        deploymentId: newDeploymentId,
        deploymentStatus: "review",
      });
    } catch (e) {
      setDeploymentError(e instanceof Error ? e.message : String(e));
      setDeploymentStatus("failed");
    }
  }, [parsedManifest, manifestJson, currentStepIndex, sshKeyPath, bundleArtifact, mergedProvidedSecrets, setup, saveDeployment]);

  // Step 2: a durable operation was admitted for the reviewed plan.
  const onOperationAdmitted = useCallback(() => {
    setDeploymentStatus("deploying");
    setDeploymentError(null);
    saveDeployment({
      manifestJson,
      currentStep: currentStepIndex,
      timestamp: Date.now(),
      sshKeyPath,
      deploymentId,
      deploymentStatus: "deploying",
    });
  }, [manifestJson, currentStepIndex, sshKeyPath, deploymentId, saveDeployment]);

  // Called when the attached operation reaches a terminal state.
  const onDeploymentComplete = useCallback((success: boolean, error?: string) => {
    const newStatus = success ? "success" : "failed";
    if (success) {
      setDeploymentStatus("success");
      setDeploymentError(null);
    } else {
      setDeploymentStatus("failed");
      setDeploymentError(error || "Deployment failed");
    }
    // Save final status to localStorage
    saveDeployment({
      manifestJson,
      currentStep: currentStepIndex,
      timestamp: Date.now(),
      sshKeyPath,
      deploymentId,
      deploymentStatus: newStatus,
    });
  }, [manifestJson, currentStepIndex, sshKeyPath, deploymentId, saveDeployment]);

  // Reset manifest to defaults (keeps current step)
  const resetManifestToDefaults = useCallback(() => {
    // Push current state to history so user can undo
    historyRef.current = [...historyRef.current, manifestJson].slice(-MAX_HISTORY_SIZE);
    futureRef.current = [];

    setManifestJson(defaultManifestJson);
    setValidationIssues(null);
    setValidationError(null);
    setNormalizedManifest(null);
    saveDeployment({
      manifestJson: defaultManifestJson,
      currentStep: currentStepIndex,
      timestamp: Date.now(),
      sshKeyPath,
      deploymentId,
      deploymentStatus,
    });
  }, [manifestJson, defaultManifestJson, currentStepIndex, sshKeyPath, deploymentId, deploymentStatus, saveDeployment]);

  // Reset manifest but preserve scenario selection and auto-populate its ports
  const resetManifestWithScenario = useCallback((scenarioId: string, scenarioPorts: Record<string, number>) => {
    // Push current state to history so user can undo
    historyRef.current = [...historyRef.current, manifestJson].slice(-MAX_HISTORY_SIZE);
    futureRef.current = [];

    const parsedDefault = JSON.parse(defaultManifestJson) as DeploymentManifest;
    const newManifest: DeploymentManifest = {
      ...parsedDefault,
      scenario: { id: scenarioId },
      dependencies: {
        ...parsedDefault.dependencies,
        scenarios: [scenarioId],
        resources: parsedDefault.dependencies?.resources ?? [],
      },
      ports: scenarioPorts,
    };
    const json = JSON.stringify(newManifest, null, 2);

    setManifestJson(json);
    setValidationIssues(null);
    setValidationError(null);
    setNormalizedManifest(null);
    saveDeployment({
      manifestJson: json,
      currentStep: currentStepIndex,
      timestamp: Date.now(),
      sshKeyPath,
      deploymentId,
      deploymentStatus,
    });
  }, [manifestJson, defaultManifestJson, currentStepIndex, sshKeyPath, deploymentId, deploymentStatus, saveDeployment]);

  // Full reset (returns to step 0, clears everything)
  const reset = useCallback(() => {
    clearSavedDeployment();
    historyRef.current = [];
    futureRef.current = [];
    setCurrentStepIndex(0);
    setManifestJson(defaultManifestJson);
    setValidationIssues(null);
    setValidationError(null);
    setNormalizedManifest(null);
    setSecretsManifest(null);
    setSecretsError(null);
    setSecretsFetched(false);
    setProvidedSecrets({});
    setCustomSecrets([]);
    setBundleArtifact(null);
    setBundleError(null);
    setPreflightPassed(null);
    setPreflightChecks(null);
    setPreflightError(null);
    setPreflightOverride(false);
    setDeploymentStatus("idle");
    setDeploymentError(null);
    setDeploymentId(null);
    setSSHKeyPath(null);
    setSSHConnectionStatus("untested");
  }, [defaultManifestJson, clearSavedDeployment, setBundleArtifact]);

  // Computed state
  const canProceed = useMemo(() => {
    switch (currentStep.id) {
      case "manifest":
        // Merged manifest + validate: require valid JSON AND no blocking validation errors.
        // Optional strict mode can also require a successful SSH connectivity check.
        if (!(
          parsedManifest.ok &&
          validationIssues !== null &&
          validationIssues.filter((i) => i.severity === "error").length === 0
        )) {
          return false;
        }

        const server = parsedManifest.value.target?.vps?.host?.trim();
        if (setup && (validatedWebsite !== parsedManifest.value || !server || server === "203.0.113.10")) return false;
        if (
          REQUIRE_SSH_SUCCESS_FOR_MANIFEST &&
          parsedManifest.value.target?.vps?.host
        ) {
          return sshConnectionStatus === "success";
        }

        return true;
      case "secrets":
        // Must have completed fetch attempt
        if (!secretsFetched || (setup && secretsError)) return false;
        // Validate custom secrets if any are defined
        if (customSecrets.length > 0 && !customSecretsValidation.isValid) return false;
        // If no secrets manifest (null response), no secrets required - can proceed
        if (!secretsManifest) return true;
        // Check all required user_prompt secrets are provided
        const requiredUserPrompt = secretsManifest.bundle_secrets.filter(
          (s) => s.class === "user_prompt" && s.required
        );
        return requiredUserPrompt.every((s) => {
          const key = s.target.name || s.id;
          return providedSecrets[key]?.trim();
        });
      case "build":
        return bundleArtifact !== null;
      case "preflight":
        // Allow proceeding if passed, OR if user explicitly overrides (checks must have run)
        return preflightPassed === true || (preflightOverride && preflightChecks !== null);
      case "deploy":
        return deploymentStatus === "success";
      default:
        return false;
    }
  }, [currentStep.id, setup, validatedWebsite, secretsError, parsedManifest, validationIssues, secretsFetched, secretsManifest, providedSecrets, bundleArtifact, preflightPassed, preflightOverride, preflightChecks, deploymentStatus, sshConnectionStatus, customSecrets.length, customSecretsValidation.isValid]);

  const hasSavedProgress = saved !== null && saved.manifestJson !== defaultManifestJson;

  return {
    setup, starting, setupError,
    // Navigation
    currentStepIndex,
    currentStep,
    steps: WIZARD_STEPS,
    goToStep,
    goNext,
    goBack,
    canProceed,
    hasSavedProgress,

    // Manifest
    manifestJson,
    setManifestJson: updateManifestJson,
    parsedManifest,

    // Undo/redo
    undo,
    redo,
    canUndo,
    canRedo,

    // Reset options
    resetManifestToDefaults,
    resetManifestWithScenario,

    // Validation
    validationIssues,
    validationError,
    isValidating,
    validate,
    normalizedManifest,
    applyAllFixes,

    // Secrets
    secretsManifest,
    secretsError,
    isFetchingSecrets,
    secretsFetched,
    fetchSecrets,
    providedSecrets,
    setProvidedSecrets: updateProvidedSecret,

    // Custom secrets (manually added)
    customSecrets,
    addCustomSecret,
    removeCustomSecret,
    updateCustomSecret,
    customSecretsValidation,

    // Bundle
    bundleArtifact,
    setBundleArtifact,
    bundleError,
    isBuildingBundle,
    build,

    // Preflight
    preflightPassed,
    preflightChecks,
    preflightError,
    isRunningPreflight,
    preflightOverride,
    setPreflightOverride,
    runPreflight,

    // Deploy
    deploymentStatus,
    deploymentError,
    deploymentId,
    deploy,
    onOperationAdmitted,
    onDeploymentComplete,
    isReconnecting,

    // SSH
    sshKeyPath,
    setSSHKeyPath: updateSSHKeyPath,
    sshConnectionStatus,
    setSSHConnectionStatus,

    // Actions
    reset,
  };
}
