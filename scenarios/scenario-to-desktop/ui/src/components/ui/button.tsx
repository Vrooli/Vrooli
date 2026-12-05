import type { ReactNode } from "react";
import {
  ControlBase,
  type ControlBaseProps,
} from "@vrooli/react-component-library/ControlBase/1";

interface ButtonProps extends ControlBaseProps {
  icon?: ReactNode;
}

export function Button({ children, icon, ...props }: ButtonProps) {
  return (
    <ControlBase {...props}>
      {icon && (
        <span data-control-slot="icon" className="shrink-0">
          {icon}
        </span>
      )}
      <span data-control-slot="label" className="min-w-0">
        {children}
      </span>
    </ControlBase>
  );
}
