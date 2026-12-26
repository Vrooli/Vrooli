// Shared by the JSX rule and the developer runtime. Reuse one segmenter
// across a collection instead of constructing one per row.
const segmenter = typeof Intl.Segmenter === "function"
  ? new Intl.Segmenter(undefined, { granularity: "grapheme" })
  : null;

export function graphemeCount(value) {
  let count = 0;
  for (const _ of segmenter ? segmenter.segment(value) : value) count++;
  return count;
}

// CollectionList reads literal top-level names, including names with dots.
// Its key and renderer callbacks independently replace those field accesses.
// Never execute application callbacks during validation.
export function collectionFields(rule, fields, hasKeyCallback, hasRenderer) {
  const stableIdField = hasKeyCallback ? undefined : fields?.key ?? rule.stableIdField;
  const labelField = hasRenderer ? undefined : fields?.title ?? rule.labelField;
  const requiredFields = [...new Set([stableIdField, labelField].filter(Boolean))];
  return {
    ...rule, stableIdField, labelField, requiredFields,
    requiredFieldTypes: Object.fromEntries(requiredFields.map(name => [name, "string"])),
  };
}

// A collection may specify a count without a policy (legacy exact count).
// The action-slot evaluator supplies a default limit of one.
export function violatesPrimaryCount(rule, count, limit = rule.primaryCount) {
  return rule.primaryAction === "optional" ? count > limit : count !== limit;
}
