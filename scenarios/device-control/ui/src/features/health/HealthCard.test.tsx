import { screen } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { create } from "@bufbuild/protobuf";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { ResponseSchema } from "@vrooli/proto-types/device-control/v1/shared/health_pb";
import type { HealthResponse } from "../../api/health";

const { fetchHealth } = vi.hoisted(() => ({ fetchHealth: vi.fn<() => Promise<HealthResponse>>() }));

vi.mock("../../api/health", () => ({ fetchHealth }));

import { HealthCard } from "./HealthCard";

describe("HealthCard build identity", () => {
  beforeEach(() => fetchHealth.mockReset());

  it("shows lifecycle-selected and embedded artifact identities separately", async () => {
    fetchHealth.mockResolvedValue(create(ResponseSchema, {
      status: "ok",
      service: "device-control-api",
      timestamp: "2026-12-03T12:00:00Z",
      buildIdentity: "sha256:selected-source",
      artifactBuildIdentity: "sha256:embedded-artifact",
    }));

    renderWithProviders(<HealthCard />);

    expect(await screen.findByTestId("health-selected-build-identity")).toHaveTextContent("sha256:selected-source");
    expect(screen.getByTestId("health-artifact-build-identity")).toHaveTextContent("sha256:embedded-artifact");
  });

  it("labels absent identities unavailable instead of implying a match", async () => {
    fetchHealth.mockResolvedValue(create(ResponseSchema, {
      status: "ok",
      service: "device-control-api",
      timestamp: "2026-12-03T12:00:00Z",
    }));

    renderWithProviders(<HealthCard />);

    const selected = await screen.findByTestId("health-selected-build-identity");
    const artifact = screen.getByTestId("health-artifact-build-identity");
    expect(selected).toHaveTextContent("health.identityUnavailable");
    expect(artifact).toHaveTextContent("health.identityUnavailable");
  });
});
