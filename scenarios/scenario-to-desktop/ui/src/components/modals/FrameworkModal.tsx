import { Cpu } from "lucide-react";
import { ResponsiveDialog } from "@vrooli/react-component-library/ResponsiveDialog/1";
import { Button } from "@vrooli/react-component-library/Button/2";

type FrameworkId = "electron";

const FRAMEWORKS: Array<{
  id: FrameworkId;
  name: string;
  summary: string;
  strengths: string[];
  tradeoffs: string[];
  bestFor: string[];
}> = [
  {
    id: "electron",
    name: "Electron",
    summary: "Chromium + Node.js, huge ecosystem, most compatibility.",
    strengths: ["Mature tooling", "Full Node access", "Largest community"],
    tradeoffs: ["Heavier bundles", "Higher memory footprint"],
    bestFor: [
      "Feature-rich apps",
      "Deep OS integration",
      "Fastest path to ship",
    ],
  },
];

const FRAMEWORK_VISUALS: Record<
  FrameworkId,
  {
    icon: typeof Cpu;
    gradient: string;
    tagline: string;
  }
> = {
  electron: {
    icon: Cpu,
    gradient: "from-[color:var(--color-primary-blue-700)]/80 via-[color:var(--color-accent-indigo-600)]/70 to-[color:var(--color-neutral-slate-700)]/70",
    tagline: "Most compatible today",
  },
};

interface FrameworkModalProps {
  open: boolean;
  selectedFramework: string;
  onSelect: (framework: FrameworkId) => void;
  onClose: () => void;
}

export function FrameworkModal({
  open,
  selectedFramework,
  onSelect,
  onClose,
}: FrameworkModalProps) {
  return (
    <ResponsiveDialog
      open={open}
      onClose={onClose}
      title="Choose a framework"
      closeLabel="Close framework chooser"
      size="lg"
      panelClassName="border border-[color:var(--color-neutral-slate-800)] bg-[color:var(--color-neutral-slate-950)]/90 text-[color:var(--color-neutral-slate-100)] shadow-xl"
      contentClassName="space-y-4"
    >
      <p className="-mt-3 text-sm text-app-muted-foreground">
        Electron is the supported desktop framework.
      </p>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="text-sm text-[color:var(--color-neutral-slate-300)]">
          Current selection:{" "}
          <span className="font-semibold text-[color:var(--color-neutral-slate-100)]">
            {selectedFramework}
          </span>
        </p>
      </div>

      <div className="grid gap-4">
        {FRAMEWORKS.map((framework) => {
          const isSelected = selectedFramework === framework.id;
          const visual = FRAMEWORK_VISUALS[framework.id];
          return (
            <div
              key={framework.id}
              className={`rounded-lg border border-[color:var(--color-neutral-slate-800)]/80 bg-[color:var(--color-neutral-slate-950)]/60 p-4 transition-all ${
                isSelected
                  ? "shadow-[inset_0_0_0_2px_rgba(59,130,246,0.9)]"
                  : ""
              } hover:scale-[1.01]`}
            >
              <div
                className={`mb-3 flex items-center gap-3 rounded-md bg-gradient-to-r ${visual.gradient} p-3`}
              >
                <visual.icon className="h-6 w-6 text-[color:var(--color-contrast-light)]/90" />
                <div>
                  <p className="text-sm font-semibold text-[color:var(--color-contrast-light)]">
                    {framework.name}
                  </p>
                  <p className="text-xs text-[color:var(--color-neutral-slate-100)]/90">{visual.tagline}</p>
                </div>
              </div>

              <div className="flex items-center justify-between gap-3">
                <div>
                  <p className="text-xs text-app-muted-foreground">{framework.summary}</p>
                </div>
              </div>

              <div className="mt-3 space-y-2 text-xs text-[color:var(--color-neutral-slate-300)]">
                <div>
                  <p className="text-[color:var(--color-neutral-slate-200)]">Strengths</p>
                  <p>{framework.strengths.join(" · ")}</p>
                </div>
                <div>
                  <p className="text-[color:var(--color-neutral-slate-200)]">Tradeoffs</p>
                  <p>{framework.tradeoffs.join(" · ")}</p>
                </div>
                <div>
                  <p className="text-[color:var(--color-neutral-slate-200)]">Best for</p>
                  <p>{framework.bestFor.join(" · ")}</p>
                </div>
              </div>

              <Button
                type="button"
                size="sm"
                className="mt-4 w-full"
                onClick={() => {
                  onSelect(framework.id);
                }}
                shape="square"
              >
                Select
              </Button>
            </div>
          );
        })}
      </div>
    </ResponsiveDialog>
  );
}
