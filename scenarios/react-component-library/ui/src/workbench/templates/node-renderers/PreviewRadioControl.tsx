import { createContext, useContext, useMemo, useState, type ReactNode } from "react";
import { SelectionControl } from "@vrooli/react-component-library/SelectionControl/1.0.15";

interface RadioPreviewState {
  selectedByGroup: Record<string, string>;
  select: (group: string, value: string) => void;
}

const RadioPreviewContext = createContext<RadioPreviewState | null>(null);

export function PreviewRadioProvider({ children }: { children: ReactNode }) {
  const [selectedByGroup, setSelectedByGroup] = useState<Record<string, string>>({});
  const value = useMemo<RadioPreviewState>(
    () => ({
      selectedByGroup,
      select: (group, selected) =>
        setSelectedByGroup((current) => ({ ...current, [group]: selected })),
    }),
    [selectedByGroup],
  );
  return <RadioPreviewContext.Provider value={value}>{children}</RadioPreviewContext.Provider>;
}

export function PreviewRadioControl({
  group,
  value,
  label,
  required,
  disabled,
  interactive,
}: {
  group: string;
  value: string;
  label: string;
  required: boolean;
  disabled: boolean;
  interactive: boolean;
}) {
  const preview = useContext(RadioPreviewContext);
  const checked = preview?.selectedByGroup[group] === value;
  return (
    <SelectionControl
      kind="radio"
      name={group}
      aria-label={label}
      checked={checked}
      onCheckedChange={(next) => {
        if (next) preview?.select(group, value);
      }}
      required={required}
      disabled={disabled || !interactive || !preview}
    />
  );
}
