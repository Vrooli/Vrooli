import type { InputHTMLAttributes, TextareaHTMLAttributes } from "react";
import { LoaderCircle } from "lucide-react";

import { FormField } from "@vrooli/react-component-library/FormField/1";
import { Input } from "@vrooli/react-component-library/Input/1";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";

type FieldMessage = { label?: string; hint?: string; error?: string; warning?: string };

function messageFor({ hint, error, warning }: FieldMessage) {
  if (error) return { error };
  if (warning) return { description: <span role="status" className="text-[color:var(--color-warning-amber-400)]">{warning}</span> };
  if (hint) return { description: hint };
  return {};
}

export function DeploymentInput({ label, hint, error, warning, isLoading, className, ...props }: FieldMessage & {
  isLoading?: boolean;
  className?: string;
} & InputHTMLAttributes<HTMLInputElement>) {
  const input = <Input {...props} className={isLoading ? `pr-8 ${className ?? ""}` : className} />;
  const field = label
    ? <FormField label={label} {...messageFor({ label, hint, error, warning })} control={input} />
    : input;
  return (
    <div className="relative">
      {field}
      {isLoading && (
        <LoaderCircle aria-label="Checking" className="absolute right-3 top-9 h-4 w-4 animate-spin text-[color:var(--color-neutral-slate-500)]" />
      )}
    </div>
  );
}

export function DeploymentTextarea({ label, hint, error, className, ...props }: FieldMessage & {
  className?: string;
} & TextareaHTMLAttributes<HTMLTextAreaElement>) {
  return (
    label
      ? <FormField label={label} {...messageFor({ label, hint, error })} control={<Textarea {...props} className={className} />} />
      : <Textarea {...props} className={className} />
  );
}
