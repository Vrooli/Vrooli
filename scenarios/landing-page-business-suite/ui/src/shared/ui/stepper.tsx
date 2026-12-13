import { Check } from "lucide-react";
import { cn } from "../lib/utils";

export interface Step {
  id: string;
  label: string;
  description?: string;
}

export type StepperStatus = "pending" | "running" | "completed" | "failed" | "skipped";

interface StepperProps extends React.HTMLAttributes<HTMLElement> {
  steps: Step[];
  currentStep: number;
  onStepClick?: (stepIndex: number) => void;
  stepStates?: StepperStatus[];
  allowFutureClicks?: boolean;
  displayedStep?: number;
}

export function Stepper({
  steps,
  currentStep,
  onStepClick,
  stepStates,
  allowFutureClicks,
  displayedStep,
  className,
  ...props
}: StepperProps) {
  return (
    <nav aria-label="Progress" className={cn("w-full", className)} {...props}>
      <ol className="flex items-center">
        {steps.map((step, index) => {
          const status = stepStates?.[index];
          const isCompleted = status ? status === "completed" : index < currentStep;
          const isCurrent = status ? status === "running" : index === currentStep;
          const isSkipped = status === "skipped";
          const isDisplayed = typeof displayedStep === "number" && displayedStep === index;
          const isClickable = Boolean(
            onStepClick && (allowFutureClicks || index <= currentStep),
          );

          return (
            <li
              key={step.id}
              className={cn(
                "relative flex-1",
                index !== steps.length - 1 && "pr-8 sm:pr-12"
              )}
            >
              {/* Connector line */}
              {index !== steps.length - 1 && (
                <div
                  className="absolute top-4 left-0 -right-4 sm:-right-6 h-0.5 w-full"
                  aria-hidden="true"
                >
                  <div
                    className={cn(
                      "h-full transition-colors duration-300",
                      isCompleted ? "bg-app-success" : isSkipped ? "bg-app-surface/70" : "bg-app-surface"
                    )}
                  />
                </div>
              )}

              <button
                type="button"
                onClick={() => isClickable && onStepClick?.(index)}
                disabled={!isClickable}
                className={cn(
                  "group relative flex flex-col items-center",
                  isClickable && "cursor-pointer",
                  !isClickable && "cursor-default"
                )}
              >
                {/* Step circle */}
                <span
                  className={cn(
                    "relative z-10 flex h-8 w-8 items-center justify-center rounded-full border-2 transition-all duration-300",
                    isCompleted && "bg-app-success border-app-success",
                    isCurrent && "bg-app-surface border-app-primary ring-4 ring-app-focus/20",
                    isSkipped && "bg-app-surface border-app-border",
                    !isCompleted && !isCurrent && !isSkipped && "bg-app-surface border-app-border",
                    isDisplayed && !isCurrent && "ring-2 ring-app-focus/40 border-app-border",
                    isClickable && !isCurrent && "group-hover:border-app-border"
                  )}
                >
                  {isCompleted ? (
                    <Check className="h-4 w-4 text-app-foreground" />
                  ) : (
                    <span
                      className={cn(
                        "text-sm font-medium",
                        isCurrent ? "text-app-primary" : isDisplayed ? "text-app-muted-foreground" : isSkipped ? "text-app-muted-foreground" : "text-app-muted-foreground"
                      )}
                    >
                      {index + 1}
                    </span>
                  )}
                </span>

                {/* Step label */}
                <span
                  className={cn(
                    "mt-2 text-xs font-medium text-center transition-colors hidden sm:block",
                    isCompleted && "text-app-success",
                    isCurrent && "text-app-primary",
                    isDisplayed && !isCurrent && "text-app-muted-foreground",
                    isSkipped && "text-app-muted-foreground",
                    !isCompleted && !isCurrent && !isSkipped && "text-app-muted-foreground"
                  )}
                >
                  {step.label}
                </span>
              </button>
            </li>
          );
        })}
      </ol>
    </nav>
  );
}
