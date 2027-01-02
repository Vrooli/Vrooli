import { type CallOptions, Code, ConnectError, createClient, type Transport } from "@connectrpc/connect";
import { CredentialsService } from "@vrooli/proto-types/vrooli-onboarding/v1/credentials/credentials_pb";
import { type Key, KeysService } from "@vrooli/proto-types/vrooli-onboarding/v1/keys/keys_pb";
import { type PermissionDescriptor, PermissionRegistryService } from "@vrooli/proto-types/vrooli-onboarding/v1/permissions/permissions_pb";
import { ownAnswer } from "./answer";

export type KeyAddress = Pick<Key, "logicalId" | "field">;

/**
 * Keys, and who may use what. A value passes through `save` and `reveal` only. It is never kept here,
 * never part of a question's name, and never handed to the query cache.
 */
export function keysApi(transport: Transport, target: string) {
  const keys = createClient(KeysService, transport);
  const store = createClient(CredentialsService, transport);
  const registry = createClient(PermissionRegistryService, transport);
  const own = ownAnswer(target);
  return {
    list: async (options?: CallOptions) => own(await keys.listKeys({ target }, options)),
    /** One key by its address, wanted by an app of yours or not. Nothing: no app on offer asks for it. */
    one: async (address: KeyAddress, options?: CallOptions): Promise<Key | null> => {
      try {
        return own(await keys.listKeys({ target, ...address }, options)).keys[0] ?? null;
      } catch (error) {
        if (ConnectError.from(error).code === Code.NotFound) return null;
        throw error;
      }
    },
    check: async ({ logicalId, field }: Key) => (await keys.checkKey({ target, logicalId, field })).key,
    save: async ({ logicalId, field }: Key, value: string) => { await store.provisionCredential({ target, logicalId, field, value }); },
    reveal: async ({ logicalId, field }: Key) => (await store.revealCredential({ target, logicalId, field, confirmReveal: true })).value,
    store: (options?: CallOptions) => store.diagnoseCredentials({ target }, options),
    /** The registry belongs to this computer. It has no other to ask about. */
    permissions: async (options?: CallOptions) => (await registry.listPermissions({}, options)).permissions,
    permission: ({ id, owner, target: bound }: PermissionDescriptor, options?: CallOptions) => registry.readPermission({ permissionId: id, owner, target: bound }, options),
    setPermission: async ({ id, owner, target: bound }: PermissionDescriptor, expectedRevision: string, value: unknown) => {
      await registry.writePermission({ permissionId: id, owner, target: bound, expectedRevision, idempotencyKey: crypto.randomUUID(), valueJson: new TextEncoder().encode(JSON.stringify(value)) });
    },
  };
}
