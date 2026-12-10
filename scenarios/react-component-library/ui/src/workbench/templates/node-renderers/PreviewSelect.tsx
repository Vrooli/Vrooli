import { useState } from "react";
import { Select, type SelectOption } from "@vrooli/react-component-library/Select/1.3.25";

export function PreviewSelect({
  label,
  options,
  placeholder,
  required,
  disabled,
  interactive,
}: {
  label: string;
  options: SelectOption[];
  placeholder?: string;
  required: boolean;
  disabled: boolean;
  interactive: boolean;
}) {
  const [value, setValue] = useState(() =>
    placeholder ? "" : (options.find((option) => !option.disabled)?.value ?? ""),
  );
  return (
    <Select
      options={options}
      aria-label={label}
      placeholder={placeholder}
      required={required}
      disabled={disabled || !interactive}
      value={value}
      onValueChange={setValue}
    />
  );
}
