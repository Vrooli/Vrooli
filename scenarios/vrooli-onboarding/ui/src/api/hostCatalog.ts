import { type CallOptions, createClient, type Transport } from "@connectrpc/connect";
import { HostService, PortableMediaOperation, type PortableMediaSource } from "@vrooli/proto-types/vrooli-onboarding/v1/host/host_pb";
import { ownAnswer } from "./answer";

/** Advanced setup: the optional catalog and its one reviewed portable-media change. */
export function hostCatalogApi(transport: Transport, target: string) {
  const host = createClient(HostService, transport);
  const own = ownAnswer(target);
  return {
    list: async (query = "", options?: CallOptions) => own(await host.listHostCatalog({ target, query }, options)),
    planPortableMedia: async (source: PortableMediaSource, archivePath = "", options?: CallOptions) =>
      await host.planPortableMedia({ target, source, archivePath }, options),
    /** Review removing only the verified private portable copy. Takes no source or path. */
    planPortableMediaRemoval: async (options?: CallOptions) =>
      await host.planPortableMedia({ target, operation: PortableMediaOperation.REMOVE }, options),
    applyPortableMedia: async (input: { source: PortableMediaSource; archivePath: string; reviewSha256: string; approve: boolean }) =>
      await host.applyPortableMedia({
        target,
        source: input.source,
        archivePath: input.archivePath,
        reviewSha256: input.reviewSha256,
        approve: input.approve,
      }),
    /** Remove only the verified copy after its own fresh review and explicit approval. */
    applyPortableMediaRemoval: async (reviewSha256: string, approve: boolean) =>
      await host.applyPortableMedia({ target, operation: PortableMediaOperation.REMOVE, reviewSha256, approve }),
    recheckPortableMedia: async (options?: CallOptions) => await host.recheckPortableMedia({ target }, options),
    planAccountTool: async (name: string, options?: CallOptions) =>
      await host.planAccountTool({ target, name }, options),
    applyAccountTool: async (input: { name: string; reviewSha256: string; approve: boolean }) =>
      await host.applyAccountTool({
        target,
        name: input.name,
        reviewSha256: input.reviewSha256,
        approve: input.approve,
      }),
  };
}
