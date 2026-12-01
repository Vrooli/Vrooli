import { ErrorBoundary, type ErrorBoundaryProps } from "./ErrorBoundary";

/** The only way to put a boundary in its error state is a child that throws while rendering. */
function Broken(): never {
  throw new Error("Render failed in RunHistory at record-0123456789abcdef");
}

export function Failing({ args }: { args: Omit<ErrorBoundaryProps, "children"> }) {
  return (
    <ErrorBoundary {...args}>
      <Broken />
    </ErrorBoundary>
  );
}
