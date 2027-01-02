import { create } from "@bufbuild/protobuf";
import { createClient } from "@connectrpc/connect";
import {
  AnalyzeClosureRequestSchema,
  AssembleExportRequestSchema,
  ListSourceTargetsRequestSchema,
  SourceRepositoryService,
  VerifyExportRequestSchema,
} from "@vrooli/proto-types/scenario-to-repository/v1/source/source_pb";

import { transport } from "./client";

export const sourceClient = createClient(SourceRepositoryService, transport);

export function listSourceTargets(kind: string, query: string) {
  return sourceClient.listSourceTargets(create(ListSourceTargetsRequestSchema, { kind, query, limit: 500 }));
}

export function analyzeSourceTarget(kind: string, id: string) {
  return sourceClient.analyzeClosure(create(AnalyzeClosureRequestSchema, { targetKind: kind, targetId: id }));
}

export function assembleSourceExport(kind: string, id: string, sourceDigest: string, layoutProfile: string) {
  const yamlScalar = (value: string) => JSON.stringify(value);
  const recipeYaml = [
    "schema_version: 1",
    `scenario: ${yamlScalar(kind === "scenario" ? id : "")}`,
    `target_kind: ${kind}`,
    `target_id: ${yamlScalar(id)}`,
    "mode: buildable_source",
    "archive: tar_gzip",
    "deterministic: true",
    `layout_profile: ${yamlScalar(layoutProfile)}`,
  ].join("\n");
  return sourceClient.assembleExport(create(AssembleExportRequestSchema, {
    targetKind: kind,
    targetId: id,
    sourceDigest,
    recipeYaml,
  }));
}

export function verifySourceExport(artifactId: string, archiveDigest: string) {
  return sourceClient.verifyExport(create(VerifyExportRequestSchema, {
    artifactId,
    expectedArchiveDigest: archiveDigest,
    verificationEnvironment: "source-ramp",
  }));
}
