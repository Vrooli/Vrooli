import { create } from "@bufbuild/protobuf";
import {
  ApplyMirrorRequestSchema,
  ConfirmMirrorRequestSchema,
  GetMirrorOperationRequestSchema,
  ListMirrorOperationsRequestSchema,
  PrepareMirrorRequestSchema,
} from "@vrooli/proto-types/git-control-tower/v1/source_mirror/source_mirror_pb";
import { sourceMirrorClient } from "./connect";

export function prepareSourceMirror(distributionId: string, repositoryId: string, destinationPrefix: string) {
  return sourceMirrorClient.prepareMirror(create(PrepareMirrorRequestSchema, {
    distributionId,
    repositoryId,
    destinationPrefix,
  }));
}

export function getSourceMirrorOperation(operationId: string) {
  return sourceMirrorClient.getMirrorOperation(create(GetMirrorOperationRequestSchema, { operationId }));
}

export function listSourceMirrorOperations(distributionId: string, repositoryId = "", pageSize = 25, pageToken = "") {
  return sourceMirrorClient.listMirrorOperations(create(ListMirrorOperationsRequestSchema, {
    distributionId,
    repositoryId,
    pageSize,
    pageToken,
  }));
}

export function confirmSourceMirror(operationId: string) {
  return sourceMirrorClient.confirmMirror(create(ConfirmMirrorRequestSchema, { operationId }));
}

export function applySourceMirror(operationId: string, intentId: string) {
  return sourceMirrorClient.applyMirror(create(ApplyMirrorRequestSchema, { operationId, intentId }));
}
