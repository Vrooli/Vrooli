/**
 * Shared transport concerns for Prompt Manager's generated Connect clients.
 *
 * Kept free of generated service modules and schemas so page entry points can
 * resolve an API base or serialize a request without pulling the whole client.
 */
import type { JsonValue } from '@bufbuild/protobuf'
import { resolveApiBase } from '@vrooli/api-base/client/resolve'

export function resolvePromptManagerConnectBase(): string {
  if (import.meta.env.MODE === 'test') {
    return window.location.origin
  }

  return resolveApiBase({ appendSuffix: false })
}

export const API_BASE = resolvePromptManagerApiBase()

export function resolvePromptManagerApiBase(): string {
  if (import.meta.env.MODE === 'test') {
    return '/api/v1'
  }

  // Use @vrooli/api-base for automatic API resolution across all deployment contexts.
  return resolveApiBase({ appendSuffix: true })
}

/**
 * Convert UI request models into protobuf JSON without leaking JavaScript-only
 * `undefined` values across the generated-client boundary.
 *
 * Optional object properties are omitted, matching JSON.stringify and the
 * protobuf JSON mapping. Undefined array entries are rejected because dropping
 * one would silently change the meaning and indexes of a repeated field.
 */
export function toProtoJson(value: unknown, path = '$'): JsonValue {
  if (value === null || typeof value === 'string' || typeof value === 'boolean') {
    return value
  }
  if (typeof value === 'number') {
    if (!Number.isFinite(value)) {
      throw new TypeError(`Non-finite protobuf JSON number at ${path}`)
    }
    return value
  }
  if (Array.isArray(value)) {
    return value.map((entry, index) => {
      if (entry === undefined) {
        throw new TypeError(`Undefined protobuf JSON array entry at ${path}[${index}]`)
      }
      return toProtoJson(entry, `${path}[${index}]`)
    })
  }
  if (typeof value === 'object') {
    const result: Record<string, JsonValue> = {}
    for (const [key, entry] of Object.entries(value)) {
      if (entry !== undefined) {
        result[key] = toProtoJson(entry, `${path}.${key}`)
      }
    }
    return result
  }
  throw new TypeError(`Unsupported protobuf JSON value at ${path}: ${typeof value}`)
}
