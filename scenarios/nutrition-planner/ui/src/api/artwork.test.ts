import { afterEach, expect, it, vi } from "vitest";
import {
  ArtworkAction, ArtworkAppearance, ArtworkKind, ArtworkState,
} from "@vrooli/proto-types/nutrition-planner/v1/artwork/artwork_pb";

import {
  artworkImageUrl, getArtworkSettings, listActiveArtwork, quoteArtwork, setArtworkPermission, updateArtwork,
} from "./artwork";

afterEach(() => vi.unstubAllGlobals());

it("round-trips artwork policy, quote, review, and active receipts over Connect", async () => {
  const workspaceId = "demo";
  const servicePath = "/vrooli.nutrition_planner.v1.artwork.ArtworkService";
  const target = { recipeId: "chickpea-bowl", recipeRevision: 9007199254740993n, kind: ArtworkKind.SCENE, appearance: ArtworkAppearance.EVENING };
  const wireTarget = {
    recipeId: "chickpea-bowl", recipeRevision: "9007199254740993", kind: "ARTWORK_KIND_SCENE", appearance: "ARTWORK_APPEARANCE_EVENING",
  };
  const receipt = { id: "art-1", target: wireTarget, modelId: "local-diffusion" };
  const request = vi.fn<typeof fetch>();
  vi.stubGlobal("fetch", request);
  for (const response of [
    { localModelReady: true },
    { localModelReady: true, localGenerationEnabled: true },
    { ...receipt, state: "ARTWORK_STATE_QUOTED", quoteExpiresAt: "2026-12-01T00:00:00Z" },
    { ...receipt, state: "ARTWORK_STATE_APPROVED", contentSha256: "art-hash" },
    { assets: [{ ...receipt, state: "ARTWORK_STATE_AVAILABLE", contentSha256: "art-hash" }] },
  ]) {
    request.mockResolvedValueOnce(Response.json(response));
  }

  await expect(getArtworkSettings(workspaceId)).resolves.toMatchObject({ localGenerationEnabled: false, localModelReady: true, jobs: [] });
  await expect(setArtworkPermission(workspaceId, true)).resolves.toMatchObject({ localGenerationEnabled: true });
  await expect(quoteArtwork(workspaceId, target, "Window light on a chickpea bowl", "another-version"))
    .resolves.toMatchObject({ id: "art-1", target, state: ArtworkState.QUOTED, maximumProviderChargeCents: 0, quoteExpiresAt: "2026-12-01T00:00:00Z" });
  await expect(updateArtwork(workspaceId, "art-1", ArtworkAction.APPROVE))
    .resolves.toMatchObject({ id: "art-1", state: ArtworkState.APPROVED, contentSha256: "art-hash" });
  await expect(listActiveArtwork(workspaceId)).resolves.toMatchObject([{ id: "art-1", state: ArtworkState.AVAILABLE, target }]);

  const calls = await Promise.all(request.mock.calls.map(async ([url, init]) => [
    url, init?.method, await new Response(init?.body).json(),
  ]));
  expect(calls).toEqual([
    [expect.stringContaining(`${servicePath}/GetArtworkSettings`), "POST", { workspaceId }],
    [expect.stringContaining(`${servicePath}/SetArtworkPermission`), "POST", { workspaceId, localGenerationEnabled: true }],
    [expect.stringContaining(`${servicePath}/QuoteArtwork`), "POST", {
      workspaceId, target: wireTarget, visualSummary: "Window light on a chickpea bowl", variationId: "another-version",
    }],
    [expect.stringContaining(`${servicePath}/UpdateArtwork`), "POST", { workspaceId, jobId: "art-1", action: "ARTWORK_ACTION_APPROVE" }],
    [expect.stringContaining(`${servicePath}/ListActiveArtwork`), "POST", { workspaceId }],
  ]);
});

it("escapes workspace and artwork IDs as individual image route segments", () => {
  expect(artworkImageUrl("home/guest", "image?#")).toMatch(/\/api\/v1\/artwork\/home%2Fguest\/image%3F%23$/);
});
