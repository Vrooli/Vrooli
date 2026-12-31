import type { ReactNode } from "react";
import { ArrowRight } from "lucide-react";

export function Commit({
  children,
  testId,
  label,
  submit,
}: {
  children: ReactNode;
  label: string;
  submit: (d: FormData) => void | Promise<void>;
  testId?: string;
}) {
  return (
    <form
      onSubmit={(event) => {
        event.preventDefault();
        void submit(new FormData(event.currentTarget));
      }}
    >
      {children}
      <button className="btn primary" type="submit" data-testid={testId}>
        {label}
        <ArrowRight />
      </button>
    </form>
  );
}
