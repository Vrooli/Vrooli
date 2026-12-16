/**
 * Hook for Signing page state management.
 * Extracts business logic from SigningPage.tsx for testability.
 */

import { useQuery, useMutation, useQueryClient } from "@tanstack/react-query";
import { useState, useEffect, useCallback } from "react";
import { fetchScenarioDesktopStatus } from "../lib/api";
import { signingConnectClient } from "../lib/api/connect";
import type {
  DiscoveredCertificate,
  SigningConfig,
  SigningReadinessResponse,
  SigningValidationResult,
  ToolDetectionResult,
} from "../domain/signing";
import {
  presentDiscoveredCertificates,
  presentSigningPrerequisites,
  presentSigningReadiness,
  presentSigningValidation,
  signingConfigFromProto,
  signingConfigToProto,
  signingPlatformToProto,
} from "../domain/signing";
import type {
  ScenarioDesktopStatus,
  ScenariosResponse,
} from "../components/scenario-inventory/types";
import {
  applyCertificateToConfig,
  type SigningPlatform,
} from "../services/signing.service";

// ============================================================================
// Types
// ============================================================================

export interface UseSigningPageProps {
  initialScenario?: string;
  onScenarioChange?: (name: string) => void;
}

export interface UseSigningPageReturn {
  // Scenarios
  scenarios: ScenarioDesktopStatus[];
  selectedScenario: string;
  setSelectedScenario: (name: string) => void;

  // Config state
  localConfig: SigningConfig;
  hasUnsavedChanges: boolean;
  configLoading: boolean;
  serverConfig: SigningConfig | null;

  // Readiness
  readinessData: SigningReadinessResponse | undefined;

  // Prerequisites
  prerequisitesData: ToolDetectionResult[];
  prerequisitesLoading: boolean;
  refetchPrerequisites: () => void;

  // Certificate discovery
  discoverPlatform: SigningPlatform;
  setDiscoverPlatform: (platform: SigningPlatform) => void;
  discovered: DiscoveredCertificate[];
  discoverPending: boolean;
  onDiscover: () => void;

  // Key generation
  keygenMessage: string | undefined;
  keygenPending: boolean;
  keyForm: { name: string; email: string; logicalId: string } | null;
  setKeyForm: (value: { name: string; email: string; logicalId: string } | null) => void;
  requestGenerateKey: () => void;
  confirmRotate: boolean;
  setConfirmRotate: (value: boolean) => void;
  submitGenerateKey: (force?: boolean) => Promise<void>;
  confirmDelete: boolean;
  setConfirmDelete: (value: boolean) => void;
  confirmDeleteConfig: () => void;

  // Validation
  validationResult: SigningValidationResult | undefined;
  validatePending: boolean;

  // Mutations
  savePending: boolean;
  saveError: Error | null;
  deletePending: boolean;
  deleteError: Error | null;
  validateError: Error | null;

  // Actions
  handleConfigChange: (updates: Partial<SigningConfig>) => void;
  handleSave: () => void;
  handleValidate: () => void;
  handleDelete: () => void;
  handleGenerateKey: () => void;
  applyCertificate: (cert: DiscoveredCertificate) => void;
  refetchConfig: () => void;
  refetchReadiness: () => void;
}

// ============================================================================
// Hook Implementation
// ============================================================================

export function useSigningPage(
  props: UseSigningPageProps,
): UseSigningPageReturn {
  const { initialScenario, onScenarioChange } = props;
  const queryClient = useQueryClient();

  // ========== Local State ==========
  const [selectedScenario, setSelectedScenarioInternal] = useState<string>("");
  const [localConfig, setLocalConfig] = useState<SigningConfig>({
    enabled: false,
  });
  const [hasUnsavedChanges, setHasUnsavedChanges] = useState(false);
  const [discoverPlatform, setDiscoverPlatform] =
    useState<SigningPlatform>("windows");
  const [discovered, setDiscovered] = useState<DiscoveredCertificate[]>([]);
  const [keyForm, setKeyForm] = useState<{ name: string; email: string; logicalId: string } | null>(null);
  const [confirmRotate, setConfirmRotate] = useState(false);
  const [confirmDelete, setConfirmDelete] = useState(false);
  const [keygenMessage, setKeygenMessage] = useState<string | undefined>();

  // ========== Queries ==========

  const { data: scenariosData } = useQuery<ScenariosResponse>({
    queryKey: ["scenarios-desktop-status"],
    queryFn: fetchScenarioDesktopStatus,
    refetchInterval: 30000,
  });

  const {
    data: configData,
    isLoading: configLoading,
    refetch: refetchConfig,
  } = useQuery({
    queryKey: ["signing-config", selectedScenario],
    queryFn: () =>
      signingConnectClient.getSigningConfig({ scenarioName: selectedScenario }),
    enabled: !!selectedScenario,
  });

  const { data: readinessData, refetch: refetchReadiness } =
    useQuery<SigningReadinessResponse>({
      queryKey: ["signing-readiness", selectedScenario],
      queryFn: async () =>
        presentSigningReadiness(
          await signingConnectClient.getSigningReadiness({
            scenarioName: selectedScenario,
          }),
        ),
      enabled: !!selectedScenario,
    });

  const {
    data: prerequisitesData,
    refetch: refetchPrerequisites,
    isFetching: prerequisitesLoading,
  } = useQuery<ToolDetectionResult[]>({
    queryKey: ["signing-prerequisites"],
    queryFn: async () =>
      presentSigningPrerequisites(
        await signingConnectClient.listSigningPrerequisites({}),
      ),
  });

  // ========== Mutations ==========

  const validateMutation = useMutation({
    mutationFn: async () => {
      const current = await signingConnectClient.getSigningConfig({
        scenarioName: selectedScenario,
      });
      return presentSigningValidation(
        await signingConnectClient.validateSigningConfig({
          scenarioName: selectedScenario,
          config: current.config,
        }),
      );
    },
  });

  const generateKeyMutation = useMutation({
    mutationFn: (payload: {
      name?: string;
      email?: string;
      passphrase?: string;
      passphrase_env?: string;
      homedir?: string;
      expiry?: string;
      logical_id?: string;
      force?: boolean;
    }) => {
      if (payload.passphrase)
        throw new Error(
          "passphrase is not supported; provide passphrase_env instead",
        );
      return signingConnectClient.generateLinuxSigningKey({
        scenarioName: selectedScenario,
        name: payload.name,
        email: payload.email,
        passphraseEnv: payload.passphrase_env,
        homedir: payload.homedir,
        expiry: payload.expiry,
        logicalId: payload.logical_id,
        force: payload.force,
        exportPublic: true,
      });
    },
    onSuccess: (resp) => {
      setHasUnsavedChanges(false);
      const custody = resp.logicalId
        ? `custodied as ${resp.logicalId}`
        : "custodied in the credential authority";
      const rotation = resp.message ? ` ${resp.message}` : "";
      setKeygenMessage(`Ready with key ${resp.fingerprint} (${custody}).${rotation}`);
      void queryClient.invalidateQueries({
        queryKey: ["signing-config", selectedScenario],
      });
      void queryClient.invalidateQueries({
        queryKey: ["signing-readiness", selectedScenario],
      });
    },
    onError: (err: unknown) => {
      const message = err instanceof Error ? err.message : String(err);
      setKeygenMessage(message);
    },
  });

  const saveMutation = useMutation({
    mutationFn: (config: SigningConfig) =>
      signingConnectClient.putSigningConfig({
        scenarioName: selectedScenario,
        config: signingConfigToProto(config),
      }),
    onSuccess: () => {
      setHasUnsavedChanges(false);
      void queryClient.invalidateQueries({
        queryKey: ["signing-config", selectedScenario],
      });
      void queryClient.invalidateQueries({
        queryKey: ["signing-readiness", selectedScenario],
      });
    },
  });

  const deleteMutation = useMutation({
    mutationFn: () =>
      signingConnectClient.deleteSigningConfig({
        scenarioName: selectedScenario,
      }),
    onSuccess: () => {
      setLocalConfig({ enabled: false });
      setHasUnsavedChanges(false);
      void queryClient.invalidateQueries({
        queryKey: ["signing-config", selectedScenario],
      });
      void queryClient.invalidateQueries({
        queryKey: ["signing-readiness", selectedScenario],
      });
    },
  });

  const discoverMutation = useMutation({
    mutationFn: async () =>
      presentDiscoveredCertificates(
        await signingConnectClient.discoverSigningCertificates({
          platform: signingPlatformToProto(discoverPlatform),
        }),
      ),
    onSuccess: (resp) => {
      setDiscovered(resp);
      if (typeof window !== "undefined") {
        const soonest = resp.find(
          (c) => !c.is_expired && typeof c.days_to_expiry === "number",
        );
        if (soonest) {
          const warning = `Signing certificate expires in ${String(soonest.days_to_expiry)} days (${soonest.expires_at || "date unknown"}).`;
          window.localStorage.setItem("std_signing_expiry_warning", warning);
        }
      }
    },
  });

  // ========== Effects ==========

  // Sync local state when config data changes
  useEffect(() => {
    if (configData?.config) {
      setLocalConfig(signingConfigFromProto(configData.config));
      setHasUnsavedChanges(false);
    } else if (configData && !configData.config) {
      setLocalConfig({ enabled: false });
      setHasUnsavedChanges(false);
    }
  }, [configData]);

  // Set initial scenario
  useEffect(() => {
    if (initialScenario) {
      setSelectedScenarioInternal(initialScenario);
    }
  }, [initialScenario]);

  // Clear keygen message when scenario changes
  useEffect(() => {
    setKeygenMessage(undefined);
  }, [selectedScenario]);

  // ========== Handlers ==========

  const setSelectedScenario = useCallback(
    (name: string) => {
      setSelectedScenarioInternal(name);
      onScenarioChange?.(name);
    },
    [onScenarioChange],
  );

  const handleConfigChange = useCallback((updates: Partial<SigningConfig>) => {
    setLocalConfig((prev) => ({ ...prev, ...updates }));
    setHasUnsavedChanges(true);
  }, []);

  const handleGenerateKey = useCallback(() => {
    if (!selectedScenario) return;
    const currentLogicalId = localConfig.linux?.managed_key?.logical_id;
    setKeyForm({ name: selectedScenario, email: "", logicalId: currentLogicalId ?? "" });
  }, [selectedScenario, localConfig]);

  const submitGenerateKey = useCallback(async (force = false) => {
    if (!keyForm) return;
    try {
      await generateKeyMutation.mutateAsync({
        name: keyForm.name || undefined,
        email: keyForm.email || undefined,
        expiry: "1y",
        logical_id: keyForm.logicalId || undefined,
        force,
      });
      setKeyForm(null);
      setConfirmRotate(false);
      await refetchConfig();
      await refetchReadiness();
    } catch (err) {
      console.error(err);
    }
  }, [keyForm, generateKeyMutation, refetchConfig, refetchReadiness]);

  const requestGenerateKey = useCallback(() => {
    if (!keyForm?.name.trim()) return;
    const currentLogicalId = localConfig.linux?.managed_key?.logical_id;
    if (currentLogicalId && currentLogicalId === (keyForm.logicalId || undefined)) setConfirmRotate(true);
    else void submitGenerateKey(false);
  }, [keyForm, localConfig, submitGenerateKey]);

  const applyCertificate = useCallback(
    (cert: DiscoveredCertificate) => {
      setHasUnsavedChanges(true);
      setLocalConfig((prev) =>
        applyCertificateToConfig(discoverPlatform, cert, prev),
      );
    },
    [discoverPlatform],
  );

  const handleSave = useCallback(() => {
    saveMutation.mutate(localConfig);
  }, [saveMutation, localConfig]);

  const handleValidate = useCallback(() => {
    validateMutation.mutate();
  }, [validateMutation]);

  const handleDelete = useCallback(() => {
    setConfirmDelete(true);
  }, [deleteMutation]);

  // ========== Return ==========

  return {
    // Scenarios
    scenarios: scenariosData?.scenarios || [],
    selectedScenario,
    setSelectedScenario,

    // Config state
    localConfig,
    hasUnsavedChanges,
    configLoading,
    serverConfig: configData?.config
      ? signingConfigFromProto(configData.config)
      : null,

    // Readiness
    readinessData,

    // Prerequisites
    prerequisitesData: prerequisitesData || [],
    prerequisitesLoading,
    refetchPrerequisites: () => {
      void refetchPrerequisites();
    },

    // Certificate discovery
    discoverPlatform,
    setDiscoverPlatform,
    discovered,
    discoverPending: discoverMutation.isPending,
    onDiscover: () => {
      discoverMutation.mutate();
    },

    // Key generation
    keygenMessage,
    keygenPending: generateKeyMutation.isPending,

    // Validation
    validationResult: validateMutation.data,
    validatePending: validateMutation.isPending,

    // Mutations
    savePending: saveMutation.isPending,
    saveError: saveMutation.error,
    deletePending: deleteMutation.isPending,
    deleteError: deleteMutation.error,
    validateError: validateMutation.error,

    // Actions
    handleConfigChange,
    handleSave,
    handleValidate,
    handleDelete,
    handleGenerateKey,
    keyForm,
    setKeyForm,
    requestGenerateKey,
    confirmRotate,
    setConfirmRotate,
    submitGenerateKey,
    confirmDelete,
    setConfirmDelete,
    confirmDeleteConfig: () => { deleteMutation.mutate(); setConfirmDelete(false); },
    applyCertificate,
    refetchConfig: () => {
      void refetchConfig();
    },
    refetchReadiness: () => {
      void refetchReadiness();
    },
  };
}
