import { fireEvent, render, screen } from "@/test-utils";
import { vi } from "vitest";
import { AssetPicker } from "./AssetPicker";

vi.mock("@stores/assetStore", () => ({
  useAssetStore: () => ({
    assets: [{ id: "logo-1", type: "logo", name: "Brand mark", thumbnail: "/logo.png" }],
    isLoading: false,
    isInitialized: true,
    initialize: vi.fn(),
  }),
}));

vi.mock("@lib/builtInAssets", () => ({
  getBuiltInAssetsByType: () => [],
  getAllBuiltInAssets: () => [],
}));

it("confirms the selected asset and closes through the released dialog", () => {
  const onSelect = vi.fn();
  const onClose = vi.fn();
  render(
    <AssetPicker
      isOpen
      onClose={onClose}
      onSelect={onSelect}
      selectedId={null}
      title="Choose watermark"
    />,
  );

  expect(screen.getByRole("dialog", { name: "Choose watermark" })).toBeInTheDocument();
  fireEvent.click(screen.getByRole("button", { name: /Brand mark/ }));
  fireEvent.click(screen.getByRole("button", { name: "Confirm" }));
  expect(onSelect).toHaveBeenCalledWith("logo-1");
  expect(onClose).toHaveBeenCalledOnce();
});
