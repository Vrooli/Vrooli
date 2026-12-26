// DOC: docs/internal/SEAMS.md#ui-and-api-contract-seam
import { fromJson, type DescMessage, type JsonValue, type MessageShape } from '@bufbuild/protobuf';

const PROTO_JSON_OPTIONS = { ignoreUnknownFields: true } as const;

/** Validate values at the untyped API boundary before handing them to protobuf. */
function toProtoJsonValue(value: unknown, path = '$', ancestors = new WeakSet()): JsonValue {
  if (value === null || typeof value === 'string' || typeof value === 'boolean') return value;
  if (typeof value === 'number' && Number.isFinite(value)) return value;
  if (Array.isArray(value)) {
    if (ancestors.has(value)) throw new TypeError(`Cyclic API JSON value at ${path}`);
    ancestors.add(value);
    const result = Array.from(value, (item, index) => toProtoJsonValue(item, `${path}[${index}]`, ancestors));
    ancestors.delete(value);
    return result;
  }
  if (typeof value === 'object' && value !== null) {
    const prototype = Object.getPrototypeOf(value);
    if (prototype !== Object.prototype && prototype !== null) throw new TypeError(`Unsupported API JSON object at ${path}`);
    if (ancestors.has(value)) throw new TypeError(`Cyclic API JSON value at ${path}`);
    ancestors.add(value);
    const result: Record<string, JsonValue> = {};
    for (const [key, item] of Object.entries(value)) {
      Object.defineProperty(result, key, { value: toProtoJsonValue(item, `${path}.${key}`, ancestors), enumerable: true, configurable: true, writable: true });
    }
    ancestors.delete(value);
    return result;
  }
  throw new TypeError(`Unsupported API JSON value at ${path}`);
}

export function parseProtoMessage<Desc extends DescMessage>(schema: Desc, data: unknown, path = '$'): MessageShape<Desc> {
  return fromJson(schema, toProtoJsonValue(data, path), PROTO_JSON_OPTIONS);
}
