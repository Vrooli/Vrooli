import { CheckCircle2, Dot, FileOutput, Info, Map, Rocket } from "lucide-react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";

interface DeploymentStepperProps {
  activeStep: number;
  onStepChange: (index: number) => void;
  hasManifest?: boolean;
}

const steps = [
  { title: "Manifest primer", icon: Info, description: "Understand what goes into a deployment manifest." },
  { title: "Check readiness", icon: Map, description: "Verify tiers and strategies for your campaign." },
  { title: "Fix blockers", icon: Rocket, description: "Jump to the right resource to define strategies." },
  { title: "Export manifest", icon: FileOutput, description: "Generate and download the bundle." }
];

export const DeploymentStepper = ({
  activeStep,
  onStepChange,
  hasManifest
}: DeploymentStepperProps) => {
  return (
    <section id="anchor-stepper" className="rounded-3xl border border-app-foreground/10 bg-app-foreground/5 p-6">
      <div className="flex items-center justify-between">
        <div>
          <p className="text-xs uppercase tracking-[0.3em] text-app-success">Campaign Steps</p>
          <p className="text-lg font-semibold text-app-foreground">Skip around as needed</p>
          <p className="text-sm text-app-foreground/60">
            Start with the primer, then hop to readiness, blockers, and export without losing your place.
          </p>
        </div>
        <div className="flex items-center gap-2 text-xs text-app-foreground/60">
          <CheckCircle2 className="h-4 w-4 text-app-success" />
          <span>{hasManifest ? "Manifest generated" : "Manifest not generated yet"}</span>
        </div>
      </div>
      <div className="mt-4 flex flex-wrap gap-3">
        {steps.map((step, index) => {
          const Icon = step.icon;
          const isActive = index === activeStep;
          const isComplete = index < activeStep;
          return (
            <RclButton
              key={step.title}
              className={`group flex flex-1 min-w-[240px] items-center gap-3 rounded-2xl border px-3 py-3 text-left transition ${
                isActive
                  ? "border-app-success bg-app-success/10 shadow-[0_10px_40px_-15px_rgba(16,185,129,0.4)]"
                  : "border-app-foreground/10 bg-app-background/20 hover:border-app-foreground/30"
              }`}
              onClick={() => onStepChange(index)}
            >
              <div className="rounded-full border border-app-foreground/15 bg-app-foreground/5 p-2">
                {isComplete ? <CheckCircle2 className="h-4 w-4 text-app-success"  /> : <Icon className="h-4 w-4 text-app-foreground/60" />}
              </div>
              <div className="flex-1">
                <p className="text-xs uppercase tracking-[0.2em] text-app-foreground/60">{step.title}</p>
                <p className="text-sm text-app-foreground/80">{step.description}</p>
              </div>
              <Dot className={`h-5 w-5 ${isActive ? "text-app-success" : "text-app-foreground/40"}`} />
            </RclButton>
          );
        })}
      </div>
    </section>
  );
};
