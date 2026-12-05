import { create } from "@bufbuild/protobuf";
import type { Client } from "@connectrpc/connect";
import {
  CreateFixtureConnectionResponseSchema,
  DisconnectConnectionResponseSchema,
  IntegrationsService,
  ListConnectionsResponseSchema,
  ProviderConnectionSchema,
  SyncConnectionResponseSchema,
} from "@vrooli/proto-types/personal-planner/v1/integrations/integrations_pb";
import { afterEach, describe, expect, it, vi } from "vitest";

const client = vi.hoisted(() => ({
  listConnections: vi.fn<Client<typeof IntegrationsService>["listConnections"]>(),
  createFixtureConnection: vi.fn<Client<typeof IntegrationsService>["createFixtureConnection"]>(),
  syncConnection: vi.fn<Client<typeof IntegrationsService>["syncConnection"]>(),
  disconnectConnection: vi.fn<Client<typeof IntegrationsService>["disconnectConnection"]>(),
}));
vi.mock("@connectrpc/connect", () => ({ createClient: () => client }));

import { createFixtureConnection, disconnectConnection, fetchConnections, syncConnection } from "./integrations";

afterEach(() => vi.clearAllMocks());

describe("integrations API transport", () => {
  it("reads connection state and sends revision-protected actions", async () => {
    const connection = create(ProviderConnectionSchema, { id: "fixture-1", displayName: "Sample", revision: 3n });
    client.listConnections.mockResolvedValueOnce(create(ListConnectionsResponseSchema, { connections: [connection] }));
    client.createFixtureConnection.mockResolvedValueOnce(create(CreateFixtureConnectionResponseSchema, { connection }));
    client.syncConnection.mockResolvedValueOnce(create(SyncConnectionResponseSchema, { connection }));
    client.disconnectConnection.mockResolvedValueOnce(create(DisconnectConnectionResponseSchema, { connection }));

    expect(await fetchConnections()).toEqual([connection]);
    expect(await createFixtureConnection("Sample")).toBe(connection);
    expect(await syncConnection(connection)).toBe(connection);
    expect(await disconnectConnection(connection)).toBe(connection);
    expect(client.createFixtureConnection).toHaveBeenCalledWith({ displayName: "Sample" });
    expect(client.syncConnection).toHaveBeenCalledWith({ id: "fixture-1", expectedRevision: 3n });
    expect(client.disconnectConnection).toHaveBeenCalledWith({ id: "fixture-1", expectedRevision: 3n });
  });

  it("rejects mutation responses without a connection", async () => {
    client.createFixtureConnection.mockResolvedValueOnce(create(CreateFixtureConnectionResponseSchema));
    client.syncConnection.mockResolvedValueOnce(create(SyncConnectionResponseSchema));
    client.disconnectConnection.mockResolvedValueOnce(create(DisconnectConnectionResponseSchema));
    const connection = create(ProviderConnectionSchema, { id: "fixture-1", revision: 1n });
    await expect(createFixtureConnection()).rejects.toThrow("connection was not returned");
    await expect(syncConnection(connection)).rejects.toThrow("connection was not returned");
    await expect(disconnectConnection(connection)).rejects.toThrow("connection was not returned");
  });
});
