import { Compass, Map } from "lucide-react";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Button } from '@vrooli/react-component-library/Button/2';
import { Skeleton } from "../components/ui/LoadingStates";
import type { JourneyId } from "../features/journeys/journeySteps";

interface JourneyCard {
  id: string;
  badge: string;
  title: string;
  description: string;
  primers: string[];
}

interface JourneyStep {
  title: string;
  description: string;
  content?: React.ReactNode;
}

interface OrientationHubProps {
  journeyCards: JourneyCard[];
  activeJourneyCard?: JourneyCard;
  activeJourney: string | null;
  journeySteps: JourneyStep[];
  journeyStep: number;
  updatedAt?: string;
  isLoading: boolean;
  onJourneySelect: (journeyId: JourneyId) => void;
  onJourneyExit: () => void;
  onJourneyNext: () => void;
  onJourneyBack: () => void;
  journeyNextDisabled?: boolean;
}

export const OrientationHub = ({
  journeyCards,
  activeJourneyCard,
  activeJourney,
  journeySteps,
  journeyStep,
  updatedAt,
  isLoading,
  onJourneySelect,
  onJourneyExit,
  onJourneyNext,
  onJourneyBack,
  journeyNextDisabled
}: OrientationHubProps) => {
  const activeStep = journeySteps[journeyStep];
  const isOrientation = activeJourney === "orientation";
  return (
    <section className="grid gap-6 lg:grid-cols-[1fr,2fr]">
      {/* LEFT SIDE: Journey Navigation (Primary - F-pattern) */}
      <div className="space-y-4">
        <div className="rounded-3xl border border-app-foreground/10 bg-app-foreground/5 p-4">
          <div className="flex items-center justify-between mb-3">
            <h3 className="text-sm font-semibold uppercase tracking-[0.3em] text-app-foreground/70">Journeys</h3>
            <Compass className="h-4 w-4 text-app-foreground/60" />
          </div>
          <div className="grid gap-3">
            {journeyCards.map((card) => (
              <RclButton
                key={card.id}
                onClick={() => onJourneySelect(card.id as JourneyId)}
                className={`w-full rounded-2xl border px-4 py-3 text-left transition hover:border-app-foreground/40 ${
                  activeJourney === card.id ? "border-app-success bg-app-success/10" : "border-app-foreground/10 bg-app-background/30"
                }`}
              >
                <div className="flex items-center justify-between text-xs uppercase tracking-[0.2em] text-app-foreground/60">
                  <span>{card.badge}</span>
                  <span>{card.primers[0]}</span>
                </div>
                <p className="mt-1 text-base font-semibold text-app-foreground">{card.title}</p>
                <p className="text-sm text-app-foreground/60">{card.description}</p>
              </RclButton>
            ))}
          </div>
        </div>
      </div>
      {/* RIGHT SIDE: Journey Content (Secondary) */}
      <div className="rounded-3xl border border-app-foreground/10 bg-app-foreground/5 p-6">
        <div className="flex items-center justify-between">
          <div>
            <p className="text-xs uppercase tracking-[0.3em] text-app-success">Guided Journey</p>
            <h2 className="mt-1 text-2xl font-semibold text-app-foreground">
              {activeJourney ? activeJourneyCard?.title || "Journey" : "Get Started"}
            </h2>
          </div>
          <div className="rounded-full border border-app-foreground/10 px-3 py-1 text-xs text-app-foreground/70">
            {isLoading ? (
              <Skeleton className="h-3 w-16" variant="text"  />
            ) : (
              <>Updated {updatedAt ? new Date(updatedAt).toLocaleTimeString() : "—"}</>
            )}
          </div>
        </div>
        {!activeJourney || journeySteps.length === 0 ? (
          <div className="mt-6">
            <p className="text-app-foreground/70">Select a journey from the left to begin your guided experience.</p>
            <div className="mt-4 rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-4">
              <p className="text-sm text-app-foreground/60">
                💡 <strong className="text-app-foreground">Tip:</strong> Start with the Orientation journey to get familiar with your security posture.
              </p>
            </div>
          </div>
        ) : (
          <div className="mt-6 space-y-4">
            {isOrientation ? (
              <div className="flex items-center justify-between">
                <p className="text-xs text-app-foreground/50">
                  Step {journeyStep + 1} of {journeySteps.length}
                </p>
                <Map className="h-4 w-4 text-app-foreground/40" />
              </div>
            ) : null}
            <div>
              <h3 className="text-xl font-semibold text-app-foreground">{activeStep?.title}</h3>
              <p className="mt-1 text-sm text-app-foreground/60">{activeStep?.description}</p>
            </div>
            <div className="rounded-2xl border border-app-foreground/10 bg-app-background/20 p-4">
              {activeStep?.content}
            </div>
            {isOrientation ? (
              <div className="flex items-center justify-between pt-4 border-t border-app-foreground/10">
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={onJourneyExit}
                  className="text-xs uppercase tracking-[0.2em]"
                >
                  Exit Journey
                </Button>
                <div className="space-x-2">
                  <Button variant="secondary" size="sm" onClick={onJourneyBack} disabled={journeyStep === 0} style={({ background: "transparent" })}>
                    ← Back
                  </Button>
                  <Button
                    size="sm"
                    onClick={onJourneyNext}
                    disabled={journeyStep >= journeySteps.length - 1 || journeyNextDisabled}
                  >
                    Next →
                  </Button>
                </div>
              </div>
            ) : null}
          </div>
        )}
      </div>
    </section>
  );
};
