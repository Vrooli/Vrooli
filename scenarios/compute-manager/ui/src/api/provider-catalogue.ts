import { create } from "@bufbuild/protobuf";
import { createClient } from "@connectrpc/connect";
import {
  GetReadinessRequestSchema,
  ListProvidersRequestSchema,
  SetupService,
} from "@vrooli/proto-types/compute-manager/v1/setup/setup_pb";

import { transport } from "./client";

export const setup = createClient(SetupService, transport);

// A catalogue entry remains public even when its operator-only status is unavailable.
export async function fetchProviderReadiness(providerId: string) {
  const response = await setup.getReadiness(create(GetReadinessRequestSchema, { providerId })).catch(() => undefined);
  return response?.readiness;
}

export async function fetchProviderCatalogue() {
  const { providers } = await setup.listProviders(create(ListProvidersRequestSchema));
  const readiness = await Promise.all(providers.map(async (provider) => {
    return [provider.id, await fetchProviderReadiness(provider.id)] as const;
  }));
  return { providers, readiness: Object.fromEntries(readiness) };
}
