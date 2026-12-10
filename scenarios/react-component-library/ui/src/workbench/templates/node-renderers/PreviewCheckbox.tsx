import { useState } from "react";
import { SelectionControl } from "@vrooli/react-component-library/SelectionControl/1.0.15";

export function PreviewCheckbox({
  label,
  required,
  disabled,
  interactive,
}: {
  label: string;
  required: boolean;
  disabled: boolean;
  interactive: boolean;
}) {
  const [checked, setChecked] = useState(false);
  return (
    <SelectionControl
      kind="checkbox"
      aria-label={label}
      checked={checked}
      onCheckedChange={setChecked}
      required={required}
      disabled={disabled || !interactive}
    />
  );
}
