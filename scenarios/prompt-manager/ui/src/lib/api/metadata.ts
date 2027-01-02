import { create, toJson, type JsonValue } from '@bufbuild/protobuf'
import { createClient } from '@connectrpc/connect'
import { createConnectTransport } from '@connectrpc/connect-web'
import {
  MetadataService,
  FetchOpenGraphRequestSchema,
  OpenGraphMetadataSchema,
} from '@vrooli/proto-types/prompt-manager/v1/metadata/metadata_pb'
import { LinkPreviewDataSchema, type LinkPreviewData } from '@/lib/schemas/search.schema'
import { parseOrThrow } from '@/lib/schemas/safeParse'
import { resolvePromptManagerConnectBase } from './core'

const metadataClient = createClient(
  MetadataService,
  createConnectTransport({ baseUrl: resolvePromptManagerConnectBase() }),
)

/**
 * Fetch OpenGraph metadata preview for a URL.
 * @param url - The URL to fetch preview for
 * @returns Preview data or null if unavailable
 */
export async function fetchLinkPreview(url: string): Promise<LinkPreviewData | null> {
  const response = await metadataClient.fetchOpenGraph(create(FetchOpenGraphRequestSchema, { url }))
  const wire = toJson(OpenGraphMetadataSchema, response) as Record<string, JsonValue>
  const normalized: Record<string, JsonValue> = { ...wire, site_name: response.siteName }
  delete normalized.siteName
  return parseOrThrow(LinkPreviewDataSchema, normalized, 'MetadataService.FetchOpenGraph')
}
