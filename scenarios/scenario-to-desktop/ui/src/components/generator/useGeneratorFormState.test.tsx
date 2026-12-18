import { act, renderHook, waitFor } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { create } from "@bufbuild/protobuf";
import { useGeneratorFormState } from "./useGeneratorFormState";
import { createHookWrapper } from "@vrooli/api-base/testing";
import { useFormStore, usePipelineStore } from "../../store";
import {
  pipelineConnectClient,
  signingConnectClient,
} from "../../lib/api/connect";
import { createPipelineStatus } from "../../test-utils/mocks";
import {
  StageName,
  StageStatus,
} from "@vrooli/proto-types/scenario-to-desktop/v1/shared/common_pb";
import {
  ActivePipelineResponseSchema,
  StartActivePipelineResponseSchema,
} from "@vrooli/proto-types/scenario-to-desktop/v1/pipeline/types_pb";
import {
  ReadinessResponseSchema,
  SigningConfigResponseSchema,
} from "@vrooli/proto-types/scenario-to-desktop/v1/domain/signing_pb";

vi.mock("../../lib/api", async (importOriginal) => {
  const actual = await importOriginal<typeof import("../../lib/api")>();
  return {
    ...actual,
    fetchScenarioDesktopStatus: async () => ({ scenarios: [] }),
    fetchProxyHints: async () => null,
    fetchBundleManifest: async () => null,
    fetchScenarioState: async () => ({ state: null, found: false }),
    saveScenarioState: async () => ({ success: true, updated_at: "" }),
    probeEndpoints: vi.fn(),
  };
});

const props = {
  selectedTemplate: "basic",
  onTemplateChange: vi.fn(),
  scenarioName: "",
  onScenarioNameChange: vi.fn(),
  onOpenSigningTab: vi.fn(),
};

describe("useGeneratorFormState", () => {
  beforeEach(() => {
    vi.clearAllMocks();
    useFormStore.getState().resetFormState();
    usePipelineStore.getState().reset();
    usePipelineStore.setState({ scenarioName: null });
  });

  afterEach(() => {
    vi.restoreAllMocks();
  });

  it("normalizes the server type when a deployment mode only supports external connections", () => {
    const { wrapper } = createHookWrapper();
    const { result } = renderHook(() => useGeneratorFormState(props), {
      wrapper,
    });

    act(() => {
      result.current.setServerType("node");
      result.current.handleDeploymentChange("cloud-api");
    });

    expect(result.current.deploymentMode).toBe("cloud-api");
    expect(result.current.serverType).toBe("external");
  });

  it("applies a saved desktop connection to generation inputs", () => {
    const { wrapper } = createHookWrapper();
    const { result } = renderHook(() => useGeneratorFormState(props), {
      wrapper,
    });

    act(() => {
      result.current.applySavedConnection({
        deployment_mode: "external-server",
        proxy_url: "https://desktop.example.test",
        auto_manage_vrooli: true,
        vrooli_binary_path: "/opt/vrooli/bin/vrooli",
        bundle_manifest_path: "/tmp/app/manifest.json",
        app_display_name: "Example Desktop",
        app_description: "A generated desktop application",
        icon: "/tmp/app/icon.png",
        server_type: "node",
      });
    });

    expect(result.current.deploymentMode).toBe("external-server");
    expect(result.current.proxyUrl).toBe("https://desktop.example.test");
    expect(result.current.autoManageTier1).toBe(true);
    expect(result.current.vrooliBinaryPath).toBe("/opt/vrooli/bin/vrooli");
    expect(result.current.bundleManifestPath).toBe("/tmp/app/manifest.json");
    expect(result.current.appDisplayName).toBe("Example Desktop");
    expect(result.current.appDescription).toBe(
      "A generated desktop application",
    );
    expect(result.current.iconPath).toBe("/tmp/app/icon.png");
    expect(result.current.serverType).toBe("node");
  });

  it("blocks generation and exposes actionable validation errors before starting a pipeline", async () => {
    const { wrapper } = createHookWrapper();
    const { result } = renderHook(() => useGeneratorFormState(props), {
      wrapper,
    });
    const preventDefault = vi.fn();

    await act(async () => {
      await result.current.handleSubmit({ preventDefault } as never);
    });

    await waitFor(() => {
      expect(result.current.validationErrors.length).toBeGreaterThan(0);
    });
    expect(preventDefault).toHaveBeenCalledOnce();
    expect(usePipelineStore.getState().pipelineId).toBeNull();
  });

  it.each([false, true])(
    "sends sign=%s from the generator signing toggle",
    async (sign) => {
      const scenarioName = "test-scenario";
      const pipeline = createPipelineStatus({
        scenarioName,
        status: StageStatus.COMPLETED,
      });
      vi.spyOn(pipelineConnectClient, "getActive").mockResolvedValue(
        create(ActivePipelineResponseSchema, { pipeline }),
      );
      vi.spyOn(pipelineConnectClient, "get").mockResolvedValue(pipeline);
      const startActive = vi
        .spyOn(pipelineConnectClient, "startActive")
        .mockResolvedValue(
          create(StartActivePipelineResponseSchema, { pipeline }),
        );
      vi.spyOn(signingConnectClient, "getSigningConfig").mockResolvedValue(
        create(SigningConfigResponseSchema, { config: { enabled: true } }),
      );
      vi.spyOn(signingConnectClient, "getSigningReadiness").mockResolvedValue(
        create(ReadinessResponseSchema, { ready: true }),
      );

      const { wrapper } = createHookWrapper();
      const { result } = renderHook(
        () => useGeneratorFormState({ ...props, scenarioName }),
        { wrapper },
      );
      await waitFor(() => {
        expect(result.current.signingConfig?.enabled).toBe(true);
        expect(result.current.signingReadiness?.ready).toBe(true);
      });

      act(() => {
        result.current.handleDeploymentChange("external-server");
        result.current.setProxyUrl("https://desktop.example.test");
        result.current.setAppDisplayName("Example Desktop");
        result.current.setAppDescription("A generated desktop application");
        result.current.setSigningEnabledForBuild(sign);
      });

      await act(async () => {
        await result.current.handleSubmit({ preventDefault: vi.fn() } as never);
      });

      expect(startActive).toHaveBeenCalledExactlyOnceWith({
        scenarioName,
        configOverrides: expect.objectContaining({
          stopAfterStage: StageName.GENERATE,
          sign,
        }),
      });
    },
  );
});
