import { create } from "@bufbuild/protobuf";
import {
  ApplyMirrorRequestSchema,
  ConfirmMirrorRequestSchema,
  GetMirrorOperationRequestSchema,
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

export function confirmSourceMirror(operationId: string, acknowledgeUnresolved: boolean) {
  return sourceMirrorClient.confirmMirror(create(ConfirmMirrorRequestSchema, { operationId, acknowledgeUnresolved }));
}

export function applySourceMirror(operationId: string, intentId: string) {
  return sourceMirrorClient.applyMirror(create(ApplyMirrorRequestSchema, { operationId, intentId }));
}
