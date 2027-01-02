import { fileURLToPath } from "node:url";

// Production and isolated builds must encode requests with the same descriptors.
// pnpm's file copy can predate local protocol generation.
export function resolveWorkspaceProtos({ alias = {}, dedupe = [] } = {}) {
  return {
    alias: {
      ...alias,
      "@vrooli/proto-types": fileURLToPath(new URL("../../../../packages/proto/gen/typescript", import.meta.url)),
    },
    dedupe: [...dedupe, "@bufbuild/protobuf"],
  };
}
