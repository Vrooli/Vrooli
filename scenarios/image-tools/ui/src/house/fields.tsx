import { type ReactNode } from "react";
import { useWords } from "../app/words";

interface RowProps {
  name: string;
  note?: ReactNode;
  disabled?: boolean;
}

export function Choice<T extends string | number>({
  name,
  note,
  value,
  options,
  change,
  disabled,
}: RowProps & {
  value: T;
  options: readonly (readonly [T, string])[];
  change: (option: T) => void;
}) {
  const w = useWords();
  return (
    <div className="ht-row ht-choice">
      <span>
        {w(name)}
        {note && <small>{note}</small>}
      </span>
      <span className="sw3" role="group" aria-label={w(name)}>
        {options.map(([key, label]) => (
          <button
            type="button"
            key={key}
            aria-pressed={key === value}
            disabled={disabled}
            onClick={() => {
              if (key !== value) change(key);
            }}
          >
            {w(label)}
          </button>
        ))}
      </span>
    </div>
  );
}

export function Switch({
  name,
  note,
  value,
  change,
  disabled,
}: RowProps & { value: boolean; change: (v: boolean) => void }) {
  const w = useWords();
  return (
    <label className="ht-row">
      <span>
        {w(name)}
        {note && <small>{note}</small>}
      </span>
      <input
        aria-label={w(name)}
        type="checkbox"
        role="switch"
        className="ht-toggle"
        checked={value}
        onChange={(e) => change(e.currentTarget.checked)}
        disabled={disabled}
      />
    </label>
  );
}

export function InlineError({ error, retry }: { error: unknown; retry?: () => void }) {
  const w = useWords();
  if (!error) return null;
  return (
    <div className="ht-error" role="alert">
      <span>
        {error instanceof Error
          ? w(error.message)
          : typeof error === "string"
            ? w(error)
            : w("Something went wrong.")}
      </span>
      {retry && (
        <button type="button" className="line" onClick={retry}>
          {w("Try again")}
        </button>
      )}
    </div>
  );
}
