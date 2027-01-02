import * as React from "react";
import { Slot } from "@radix-ui/react-slot";
import { cva, type VariantProps } from "class-variance-authority";
import { cn } from "../lib/utils";

const buttonVariants = cva(
  "inline-flex items-center justify-center rounded-full text-sm font-semibold transition-colors duration-200 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-offset-2 focus-visible:ring-offset-slate-900 disabled:pointer-events-none disabled:opacity-60",
  {
    variants: {
      variant: {
        default: "bg-accent text-app-foreground hover:bg-accent/90 focus-visible:ring-accent",
        secondary: "bg-app-foreground/10 text-app-foreground hover:bg-app-foreground/20 focus-visible:ring-app-foreground/20",
        outline: "border border-app-foreground/20 text-app-foreground hover:border-app-foreground/60 focus-visible:ring-app-foreground/40",
        ghost: "text-app-muted-foreground hover:text-app-foreground focus-visible:ring-app-foreground/30",
        muted: "bg-app-foreground/5 text-app-foreground hover:bg-app-foreground/10 focus-visible:ring-app-foreground/20",
        destructive: "bg-app-danger text-app-foreground hover:bg-app-danger focus-visible:ring-app-danger"
      },
      size: {
        default: "h-12 px-6",
        sm: "h-9 px-4",
        lg: "h-14 px-8 text-base",
        icon: "h-9 w-9 p-0"
      }
    },
    defaultVariants: {
      variant: "default",
      size: "default"
    }
  }
);

export interface ButtonProps
  extends React.ButtonHTMLAttributes<HTMLButtonElement>,
    VariantProps<typeof buttonVariants> {
  asChild?: boolean;
}

export const Button = React.forwardRef<HTMLButtonElement, ButtonProps>(
  ({ className, variant, size, asChild = false, type, ...props }, ref) => {
    const Comp = asChild ? Slot : "button";
    const componentProps = asChild
      ? props
      : {
          type: type ?? "button",
          ...props,
        };

    return (
      <Comp
        className={cn(buttonVariants({ variant, size }), className)}
        ref={ref}
        {...componentProps}
      />
    );
  }
);

Button.displayName = "Button";
