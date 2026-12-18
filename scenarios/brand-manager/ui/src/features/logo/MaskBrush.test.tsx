import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { strings } from "../../consts/strings";
import { renderWithProviders } from "../../test-utils";
import { MaskBrush } from "./MaskBrush";

describe("MaskBrush brush size control", () => {
  const context = {
    arc: vi.fn(),
    beginPath: vi.fn(),
    fill: vi.fn(),
    fillRect: vi.fn(),
    fillStyle: "",
  };

  beforeEach(() => {
    vi.clearAllMocks();
    vi.stubGlobal("PointerEvent", MouseEvent);
    vi.spyOn(HTMLCanvasElement.prototype, "getContext").mockReturnValue(context as unknown as CanvasRenderingContext2D);
    vi.spyOn(HTMLCanvasElement.prototype, "getBoundingClientRect").mockReturnValue({
      left: 0, top: 0, width: 512, height: 512, right: 512, bottom: 512, x: 0, y: 0,
      toJSON: () => ({}),
    });
  });

  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("labels the brush slider and applies its selected radius to drawing", () => {
    const { container } = renderWithProviders(<MaskBrush onSubmit={vi.fn()} />);

    const slider = screen.getByRole("slider", { name: strings.logo.maskBrushSize });
    expect(slider).toHaveValue("24");
    expect(slider).toHaveAttribute("min", "4");
    expect(slider).toHaveAttribute("max", "64");

    fireEvent.change(slider, { target: { value: "40" } });
    fireEvent.pointerDown(container.querySelector("canvas")!, {
      clientX: 100,
      clientY: 150,
    });

    expect(slider).toHaveValue("40");
    expect(context.arc).toHaveBeenCalledWith(100, 150, 40, 0, Math.PI * 2);
  });
});
