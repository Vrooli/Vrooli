import { describe, expect, it } from "vitest";
import { variantContractErrors } from "../../scripts/variant-contracts.mjs";

describe("asset variant contracts", () => {
  it("rejects exported values that drift from asset.json", () => {
    const asset = {
      schemaVersion: "1.0.0",
      catalogId: "controls.button",
      requiredStates: ["default"],
      axes: {
        variant: {
          attribute: "data-control-variant",
          export: "BUTTON_VARIANTS",
          values: ["primary", "secondary"],
          default: "primary",
        },
      },
    };
    const source = `import buttonAsset from "./asset.json";
export const BUTTON_VARIANTS = ["primary", "danger"] as const;
<button {...{ [buttonAsset.axes.variant.attribute]: variant }} />;`;

    expect(variantContractErrors(asset, source)).toContain(
      "asset.json axis variant: BUTTON_VARIANTS must read buttonAsset.axes.variant.values",
    );
  });

  it("rejects public prop types that drift from asset.json", () => {
    const asset = {
      schemaVersion: "1.0.0",
      catalogId: "controls.button",
      requiredStates: ["default"],
      axes: {
        variant: {
          attribute: "data-control-variant",
          export: "BUTTON_VARIANTS",
          typeExport: "ButtonVariant",
          values: ["primary", "secondary"],
          default: "primary",
        },
      },
    };
    const source = `import buttonAsset from "./asset.json";
export const BUTTON_VARIANTS = buttonAsset.axes.variant.values;
export type ButtonVariant = "primary" | "danger";
<button {...{ [buttonAsset.axes.variant.attribute]: variant }} />;`;

    expect(variantContractErrors(asset, source)).toContain(
      "asset.json axis variant: ButtonVariant values differ from asset.json",
    );
  });
});
