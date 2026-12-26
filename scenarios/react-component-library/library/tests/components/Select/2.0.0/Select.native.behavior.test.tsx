import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { Select, type SelectOption } from "@vrooli/react-component-library/Select/2";

const options: SelectOption[] = [
  { value: "local", label: "Local machine" },
  { value: "remote", label: "Remote machine" },
  { value: "offline", label: "Offline machine", disabled: true },
];

describe("Select 2", () => {
  it("is the labeled native form control and submits its selected value", () => {
    render(
      <form aria-label="Machine scope">
        <label htmlFor="machine">Machine</label>
        <Select id="machine" name="machine" options={options} defaultValue="remote" />
      </form>,
    );

    const field = screen.getByRole("combobox", { name: "Machine" }) as HTMLSelectElement;
    expect(field.tagName).toBe("SELECT");
    expect(field).toHaveValue("remote");
    expect(new FormData(field.form!).get("machine")).toBe("remote");
  });

  it("keeps controlled and uncontrolled values on the browser control and reports native changes", () => {
    const onChange = vi.fn();
    const onValueChange = vi.fn();
    const { rerender } = render(
      <Select aria-label="Machine" options={options} defaultValue="local" onChange={onChange} onValueChange={onValueChange} />,
    );
    const field = screen.getByRole("combobox", { name: "Machine" });
    expect(field).toHaveValue("local");
    fireEvent.change(field, { target: { value: "remote" } });
    expect(field).toHaveValue("remote");
    expect(onChange).toHaveBeenCalledOnce();
    expect(onValueChange).toHaveBeenCalledWith("remote");

    rerender(<Select aria-label="Machine" options={options} value="local" onChange={onChange} onValueChange={onValueChange} />);
    expect(field).toHaveValue("local");
  });

  it("preserves required placeholder, disabled option and field/compact presentations", () => {
    render(
      <>
        <Select aria-label="Required machine" name="required" required placeholder="Choose a machine" options={options} />
        <Select aria-label="Time range" variant="compact" options={options} defaultValue="local" />
      </>,
    );

    const required = screen.getByRole("combobox", { name: "Required machine" }) as HTMLSelectElement;
    expect(required).toBeRequired();
    expect(required).toBeInvalid();
    expect(required.options).toHaveLength(4);
    expect(required.options[0]).toHaveValue("");
    expect(required.options[0]).toBeDisabled();
    expect(required.querySelector('option[value="offline"]')).toBeDisabled();
    expect(required).toHaveAttribute("data-variant", "field");
    expect(screen.getByRole("combobox", { name: "Time range" })).toHaveAttribute("data-variant", "compact");
  });

  it("forwards native disabled, invalid, test, class, style and ref contracts", () => {
    const ref = { current: null as HTMLSelectElement | null };
    render(
      <Select
        ref={ref}
        aria-label="Remote machine"
        aria-invalid="true"
        data-testid="machine-select"
        className="machine-field"
        style={{ maxWidth: 320 }}
        disabled
        options={options}
      />,
    );
    const field = screen.getByTestId("machine-select");
    expect(field).toBe(ref.current);
    expect(field).toBeDisabled();
    expect(field).toHaveAttribute("aria-invalid", "true");
    expect(field).toHaveClass("machine-field");
    expect(field).toHaveStyle({ maxWidth: "320px" });
  });
});
