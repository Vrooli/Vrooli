import { create, toJson } from '@bufbuild/protobuf'
import { createClient } from '@connectrpc/connect'
import { createConnectTransport } from '@connectrpc/connect-web'
import {
  GetGraphRequestSchema,
  GraphIndexSchema,
  GraphService,
} from '@vrooli/proto-types/prompt-manager/v1/graph/graph_pb'
import { GraphResponseSchema } from '@/lib/schemas/graph.schema'
import type { GraphResponse } from '@/lib/schemas/graph.schema'
import { parseOrThrow } from '@/lib/schemas/safeParse'
import { resolvePromptManagerConnectBase } from './core'

const graphClient = createClient(
  GraphService,
  createConnectTransport({ baseUrl: resolvePromptManagerConnectBase() }),
)

export async function getGraph(): Promise<GraphResponse> {
  const response = await graphClient.getGraph(create(GetGraphRequestSchema))
  return parseOrThrow(GraphResponseSchema, toJson(GraphIndexSchema, response), 'GraphService.GetGraph')
}
