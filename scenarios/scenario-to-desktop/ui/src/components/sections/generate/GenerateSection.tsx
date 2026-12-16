/**
 * Generate section - displays generate stage status and results from the pipeline store.
 * Also contains the submit button for starting the generation pipeline.
 */

import { forwardRef, type FormEvent } from "react";
import { Wand2, FolderOpen, Loader2, AlertCircle, Square } from "lucide-react";
import {
  SectionCard,
  getStatusDisplay,
  StageStatusOverview,
  StageAbout,
  StageDetailCard,
  StagePlaceholder,
  StageError,
} from "../shared";
import {
  usePipelineStore,
  selectStageStatus,
  selectErrorInfo,
  selectIsRunning,
  selectCurrentStage,
  selectProgress,
} from "../../../store";
import { Button } from "@vrooli/react-component-library/Button/2";
import { ValidationErrors, type ValidationError } from "../../generator";
import { formatStageName } from "../../../lib/status-display";
import { selectors } from "../../../consts/selectors";
import {
  StageName,
  StageStatus,
} from "@vrooli/proto-types/scenario-to-desktop/v1/shared/common_pb";

interface GenerateSectionProps {
  scenarioName: string;
  onRetry?: () => void;
  /** ID of the form to submit */
  formId?: string;
  /** Validation errors to display above the submit button */
  validationErrors?: ValidationError[];
  /** Callback when errors are dismissed */
  onDismissErrors?: () => void;
  /** Whether the generation is pending */
  isPending?: boolean;
  /** Whether there was an error with the mutation */
  isError?: boolean;
  /** Error message from the mutation */
  errorMessage?: string | null;
  /** Whether this is an update to an existing desktop app */
  isUpdateMode?: boolean;
  /** Direct submit handler when form is in a different section */
  onSubmit?: () => void;
}

export const GenerateSection = forwardRef<HTMLDivElement, GenerateSectionProps>(
  (
    {
      scenarioName,
      onRetry,
      formId,
      validationErrors = [],
      onDismissErrors,
      isPending = false,
      isError = false,
      errorMessage = null,
      isUpdateMode = false,
      onSubmit,
    },
    ref,
  ) => {
    const generateResult = usePipelineStore((s) => s.generateResult);
    const stageStatus = usePipelineStore(selectStageStatus(StageName.GENERATE));
    const errorInfo = usePipelineStore(selectErrorInfo);
    const clearError = usePipelineStore((s) => s.clearError);
    const resetForRetry = usePipelineStore((s) => s.resetForRetry);
    const cancelPipeline = usePipelineStore((s) => s.cancelPipeline);
    const isRunning = usePipelineStore(selectIsRunning);
    const currentStage = usePipelineStore(selectCurrentStage);
    const progress = usePipelineStore(selectProgress);

    const hasResult = Boolean(generateResult);
    const desktopPath = generateResult?.desktopPath;
    const pipelineId = generateResult?.pipelineId;
    const statusDisplay = getStatusDisplay(stageStatus, {
      [StageStatus.COMPLETED]: "Generated",
      [StageStatus.RUNNING]: "Generating",
    });
    const progressPercent = Math.round(progress * 100);

    // Handle form submission - either via form attribute or direct callback
    const handleSubmitClick = (e: FormEvent) => {
      e.preventDefault();
      if (onSubmit) {
        onSubmit();
      }
    };

    const handleCancel = () => {
      void cancelPipeline();
    };

    // Determine if the submit button should be shown
    const showSubmitButton = Boolean(formId) || Boolean(onSubmit);

    return (
      <SectionCard
        ref={ref}
        sectionId="generate"
        title="Generate"
        subtitle="Create desktop wrapper code"
        variant="pipeline"
        collapsible={true}
        contentClassName="space-y-4"
      >
        {/* Submit/Cancel button at the top of the section */}
        {showSubmitButton && (
          <div className="space-y-3">
            {/* Validation errors - shown above submit button */}
            <ValidationErrors
              errors={validationErrors}
              onDismiss={onDismissErrors ?? (() => {})}
            />

            {isRunning ? (
              <>
                {/* Progress bar when pipeline is running */}
                <div className="space-y-2">
                  <div className="flex items-center justify-between text-xs">
                    <span className="text-app-primary flex items-center gap-1.5">
                      <Loader2 className="h-3 w-3 animate-spin" />
                      {currentStage
                        ? `Running ${formatStageName(currentStage)} stage...`
                        : "Starting pipeline..."}
                    </span>
                    <span className="text-app-muted-foreground">
                      {String(progressPercent)}%
                    </span>
                  </div>
                  <div className="h-2 w-full rounded-full bg-app-surface-muted overflow-hidden">
                    <div
                      className="h-full bg-[color:var(--color-primary-blue-500)] transition-all duration-500 ease-out rounded-full"
                      style={{ width: `${String(Math.max(progressPercent, 2))}%` }}
                    />
                  </div>
                </div>

                {/* Cancel button */}
                <Button
                  type="button"
                  variant="outline"
                  onClick={handleCancel}
                  className="w-full border-[color:var(--color-danger-red-800)]/60 text-[color:var(--color-danger-red-300)] hover:bg-[color:var(--color-danger-red-950)]/30 hover:text-[color:var(--color-danger-red-200)]"
                 shape="square">
                  <Square className="mr-2 h-3.5 w-3.5" />
                  Cancel Generation
                </Button>
              </>
            ) : (
              <Button
                type={formId ? "submit" : "button"}
                form={formId}
                onClick={onSubmit ? handleSubmitClick : undefined}
                className="w-full"
                disabled={isPending || validationErrors.length > 0}
                data-testid={selectors.generator.generateSubmit}
               shape="square">
                {isPending ? (
                  <>
                    <Loader2 className="mr-2 h-4 w-4 animate-spin" />
                    Starting...
                  </>
                ) : isUpdateMode ? (
                  "Update Desktop Application"
                ) : (
                  "Generate Desktop Application"
                )}
              </Button>
            )}

            {isError && !isRunning && (
              <div className="flex items-start gap-2 rounded-lg border border-[color:var(--color-danger-red-800)]/60 bg-[color:var(--color-danger-red-950)]/30 p-3 text-sm text-[color:var(--color-danger-red-300)]">
                <AlertCircle className="h-4 w-4 mt-0.5 shrink-0 text-app-danger" />
                <div>
                  <strong>Error:</strong>{" "}
                  {errorMessage ||
                    "Generation failed. Check the Configuration section for missing fields, or try again."}
                </div>
              </div>
            )}
          </div>
        )}

        <StageAbout title="About generation">
          <p>
            The generate stage creates an Electron project scaffold stored in{" "}
            <code className="font-mono text-[color:var(--color-neutral-slate-200)]">platforms/electron</code>
            .
          </p>
        </StageAbout>

        <StageStatusOverview
          icon={Wand2}
          title="Generate Status"
          description={
            hasResult
              ? `Electron wrapper generated${pipelineId ? ` (Pipeline: ${pipelineId.slice(0, 8)}...)` : ""}`
              : "Wrapper not yet generated"
          }
          statusDisplay={statusDisplay}
        />

        {hasResult && desktopPath && (
          <StageDetailCard icon={FolderOpen} label="Desktop Application Path">
            <code className="text-xs text-[color:var(--color-neutral-slate-300)] font-mono break-all">
              {desktopPath}
            </code>
          </StageDetailCard>
        )}

        {!hasResult &&
          stageStatus === StageStatus.PENDING &&
          !showSubmitButton && (
            <StagePlaceholder
              scenarioName={scenarioName}
              withScenarioText="Complete configuration and click the Generate button above to start."
            />
          )}

        {stageStatus === StageStatus.FAILED && (
          <StageError
            stageName="Generate"
            errorInfo={errorInfo}
            onRetry={() => {
              resetForRetry();
              onRetry?.();
            }}
            onDismiss={clearError}
          />
        )}
      </SectionCard>
    );
  },
);

GenerateSection.displayName = "GenerateSection";
