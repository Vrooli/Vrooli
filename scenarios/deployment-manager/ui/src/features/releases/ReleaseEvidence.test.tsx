import { cleanup, screen } from "@testing-library/react";
import { renderWithProviders } from "@vrooli/api-base/testing";
import { afterEach, describe, expect, it } from "vitest";
import type { ReleaseDossier } from "../../lib/api";
import { Standing, Targets } from "./ReleaseEvidence";

const now = "2026-12-27T12:00:00Z";

function evidence(kind: string): ReleaseDossier {
  return {
    schema_version: 1,
    generated_at: now,
    release: {
      id: "release",
      profile_id: "profile",
      git_commit_hash: "commit",
      release_version: "2.0",
      status: "published",
      channel: "staging",
      created_at: now,
      updated_at: now,
      deployment_id: "east",
      destination_revision: {
        destination_id: kind === "cloud-provision" ? "staging.example/region" : "east",
        kind,
        channel: "staging",
        configuration_digest: "config",
      },
      platforms: [{ release_id: "release", platform: "linux-x64", status: "pending" }],
    },
    health: {
      release_id: "release",
      status: "healthy",
      observed_at: now,
      publication_verified: true,
      client_updates_healthy: false,
      known_durations_millis: {},
      supported_controls: [],
      unsupported_controls: [],
    },
  };
}

function show(dossier: ReleaseDossier) {
  renderWithProviders(
    <>
      <Standing dossier={dossier} />
      <Targets release={dossier.release} verify={() => {}} disabled={false} />
    </>,
  );
}

describe("Release evidence", () => {
  afterEach(cleanup);

  it.each(["cloud", "cloud-provision"])(
    "shows the server instead of a pending desktop download for %s",
    (kind) => {
      show(evidence(kind));
      expect(screen.getByText("Cloud publication")).toBeVisible();
      expect(screen.getByText("Verified")).toBeVisible();
      expect(screen.getByText("east")).toBeVisible();
      expect(screen.queryByText("Client updates")).toBeNull();
      expect(screen.queryByText("Pending")).toBeNull();
      expect(screen.queryByText("linux-x64")).toBeNull();
      expect(screen.queryByText("Check downloads")).toBeNull();
    },
  );

  it("keeps missing evidence and unassigned server visible", () => {
    const data = evidence("cloud-provision");
    delete data.release.deployment_id;
    data.health.status = "attention";
    data.health.publication_verified = false;
    data.health.alerts = [
      {
        code: "missing_cloud_journey",
        severity: "high",
        message: "Journey evidence is missing.",
        next_action: "Check the saved deployment.",
      },
    ];
    show(data);
    expect(screen.getByText("Unverified")).toBeVisible();
    expect(screen.getByText("Journey evidence is missing.")).toBeVisible();
    expect(screen.getByText("No server assignment recorded.")).toBeVisible();
  });

  it.each(["lpbs", "cloud"])(
    "preserves download failures and client standing on a %s release with actual desktop activity",
    (kind) => {
      const data = evidence(kind);
      data.release.platforms = [
        { release_id: "release", platform: "linux-x64", status: "failed", error: "Upload failed" },
      ];
      show(data);
      expect(screen.getByText("Client updates")).toBeVisible();
      expect(screen.getByText("Upload failed")).toBeVisible();
    },
  );
});
