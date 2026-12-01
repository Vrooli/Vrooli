import { buildApiUrl, resolveApiBase } from "@vrooli/api-base";
import { createClient } from "@connectrpc/connect";
import {
  ArtworkAction,
  ArtworkService,
  type ArtworkTarget,
} from "@vrooli/proto-types/nutrition-planner/v1/artwork/artwork_pb";

import { transport } from "./client";

const client = createClient(ArtworkService, transport);
const restBase = resolveApiBase({ appendSuffix: true });

export const artworkSettingsKey = (workspaceId: string) => ["artwork-settings", workspaceId] as const;
export const activeArtworkKey = (workspaceId: string) => ["active-artwork", workspaceId] as const;

export const getArtworkSettings = (workspaceId: string) => client.getArtworkSettings({ workspaceId });
export const setArtworkPermission = (workspaceId: string, localGenerationEnabled: boolean) =>
  client.setArtworkPermission({ workspaceId, localGenerationEnabled });
export const quoteArtwork = (workspaceId: string, target: Omit<ArtworkTarget, "$typeName">, visualSummary: string, variationId: string) =>
  client.quoteArtwork({ workspaceId, target, visualSummary, variationId });
export const updateArtwork = (workspaceId: string, jobId: string, action: ArtworkAction) =>
  client.updateArtwork({ workspaceId, jobId, action });
export const listActiveArtwork = async (workspaceId: string) =>
  (await client.listActiveArtwork({ workspaceId })).assets;

export function artworkImageUrl(workspaceId: string, id: string) {
  return buildApiUrl(`/artwork/${encodeURIComponent(workspaceId)}/${encodeURIComponent(id)}`, { baseUrl: restBase });
}
