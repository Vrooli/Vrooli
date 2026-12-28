import type { ControllerOption, GraphField } from "../api/benchmarks";

export type SchemaField = Pick<
  ControllerOption | GraphField,
  "name" | "description" | "type" | "values" | "default" | "multiline"
> & {
  format?: string;
  fields?: GraphField[];
  item?: GraphField;
};

export function schemaFieldType(field: SchemaField): string {
  if (field.type) return field.type;
  if (field.values && field.values.length > 0) return "enum";
  const fallback = (field.default ?? "").trim();
  if (fallback === "true" || fallback === "false") return "boolean";
  if (/^-?\d+$/.test(fallback)) return "integer";
  if (/^-?\d+(\.\d+)?$/.test(fallback)) return "number";
  return "string";
}
