import { useState } from "react";
import { Textarea } from "@vrooli/react-component-library/Textarea/1.1.1";

export function PreviewTextarea({
  label,
  placeholder,
  rows,
  required,
  disabled,
  interactive,
}: {
  label: string;
  placeholder?: string;
  rows?: number;
  required: boolean;
  disabled: boolean;
  interactive: boolean;
}) {
  const [value, setValue] = useState("");
  return (
    <Textarea
      aria-label={label}
      placeholder={placeholder}
      rows={rows}
      required={required}
      disabled={disabled}
      readOnly={!interactive}
      value={value}
      onChange={(event) => setValue(event.currentTarget.value)}
    />
  );
}
