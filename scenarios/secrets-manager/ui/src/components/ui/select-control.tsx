import { Children, Fragment, isValidElement, type ReactNode } from "react";
import { Select as RclSelect, type SelectOption } from "@vrooli/react-component-library/Select/2";
import type { SelectHTMLAttributes } from "react";

interface SelectControlProps extends Omit<SelectHTMLAttributes<HTMLSelectElement>, "children" | "multiple"> {
  children: ReactNode;
}

function optionText(value: ReactNode): string {
  if (typeof value === "string" || typeof value === "number") return String(value);
  if (Array.isArray(value)) return value.map(optionText).join("");
  if (isValidElement<{ children?: ReactNode }>(value)) return optionText(value.props.children);
  return "";
}

function optionsFromChildren(children: ReactNode): SelectOption[] {
  return Children.toArray(children).flatMap((child) => {
    if (!isValidElement<{ value?: string; disabled?: boolean; children?: ReactNode }>(child)) return [];
    if (child.type === Fragment) return optionsFromChildren(child.props.children);
    if (typeof child.type !== "string" || child.type !== "option") return [];
    const { value = "", disabled } = child.props;
    return [{ value, label: optionText(child.props.children), disabled }];
  });
}

/** Bridges existing option JSX to the released, data-driven RCL Select API. */
export function SelectControl({ children, ...props }: SelectControlProps) {
  return <RclSelect options={optionsFromChildren(children)} {...props} />;
}
