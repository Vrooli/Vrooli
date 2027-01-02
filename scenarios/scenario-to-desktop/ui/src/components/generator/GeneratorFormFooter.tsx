/**
 * Footer section for GeneratorForm.
 * Contains validation errors display and submit button.
 */

import { Button } from "@vrooli/react-component-library/Button/2";
import { ValidationErrors, type ValidationError } from ".";

export interface GeneratorFormFooterProps {
  validationErrors: ValidationError[];
  onDismissErrors: () => void;
  isPending: boolean;
  isError: boolean;
  errorMessage: string | null;
  isUpdateMode: boolean;
}

export function GeneratorFormFooter({
  validationErrors,
  onDismissErrors,
  isPending,
  isError,
  errorMessage,
  isUpdateMode,
}: GeneratorFormFooterProps) {
  return (
    <>
      {/* Validation errors - shown above submit button */}
      <ValidationErrors errors={validationErrors} onDismiss={onDismissErrors} />

      <Button
        type="submit"
        className="w-full"
        disabled={isPending || validationErrors.length > 0}
       shape="square">
        {isPending
          ? "Generating..."
          : isUpdateMode
            ? "Update Desktop Application"
            : "Generate Desktop Application"}
      </Button>

      {isError && errorMessage && (
        <div className="rounded-lg bg-[color:var(--color-danger-red-900)]/20 p-3 text-sm text-[color:var(--color-danger-red-300)]">
          <strong>Error:</strong> {errorMessage}
        </div>
      )}
    </>
  );
}
