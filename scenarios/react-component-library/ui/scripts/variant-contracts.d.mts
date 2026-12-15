interface VariantAxis {
  attribute?: string;
  default?: string;
  defaultBinding?: string;
  export?: string;
  typeExport?: string;
  values?: readonly string[];
}

interface VariantAsset {
  schemaVersion?: string;
  catalogId?: string;
  requiredStates?: readonly string[];
  axes?: Record<string, VariantAxis>;
}

export function variantContractErrors(
  asset: VariantAsset,
  source: string,
  file?: string,
): string[];
