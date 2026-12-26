import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { SelectControl } from "./select-control";

describe("SelectControl", () => {
  it("converts JSX options into the released RCL Select data API", () => {
    const onChange = vi.fn();
    render(
      <SelectControl aria-label="Model" value="second" onChange={onChange}>
        <option value="first">First model</option>
        {[{ id: "second", name: "Second model" }].map((model) => (
          <option key={model.id} value={model.id}>{model.name}</option>
        ))}
      </SelectControl>,
    );

    const select = screen.getByRole("combobox", { name: "Model" });
    expect(select).toHaveValue("second");
    expect(screen.getByRole("option", { name: "Second model" })).toBeInTheDocument();
    fireEvent.change(select, { target: { value: "first" } });
    expect(onChange).toHaveBeenCalledTimes(1);
    expect(onChange.mock.calls[0]?.[0].target).toBe(select);
  });
});
