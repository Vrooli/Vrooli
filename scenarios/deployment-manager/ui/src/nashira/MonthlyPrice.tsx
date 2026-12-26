import { useRef, useState } from "react";
import { Minus, Plus } from "lucide-react";

import { maxCents, monthlyAmount, priceCents } from "./pricing";

export function MonthlyPrice({
  cents,
  change,
  disabled = false,
  showInterval = false,
}: {
  cents: number;
  change: (cents: number) => void;
  disabled?: boolean;
  showInterval?: boolean;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const amount = useRef<HTMLInputElement>(null);
  const [text, setText] = useState("");
  const parsed = priceCents(text);
  return (
    <>
      <div className="price big">
        <button
          type="button"
          aria-label="Less"
          disabled={disabled || !cents}
          onClick={() => change(Math.max(0, cents - 100))}
        >
          <Minus size={22} />
        </button>
        <button
          type="button"
          className="monthly-amount"
          disabled={disabled}
          aria-label={"Enter monthly price, " + monthlyAmount(cents)}
          onClick={() => {
            setText((cents / 100).toFixed(2));
            dialog.current?.showModal();
            amount.current?.focus();
            requestAnimationFrame(() => amount.current?.select());
          }}
        >
          <strong>
            {cents || showInterval ? monthlyAmount(cents) : "Free"}
          </strong>
        </button>
        <button
          type="button"
          aria-label="More"
          disabled={disabled || cents === maxCents}
          onClick={() => change(Math.min(maxCents, cents + 100))}
        >
          <Plus size={22} />
        </button>
        {showInterval && <span>a month</span>}
      </div>
      <dialog
        ref={dialog}
        aria-label="Monthly price"
        className="monthly-dialog"
      >
        <form
          onSubmit={(e) => {
            e.preventDefault();
            if (parsed === null || disabled) return;
            change(parsed);
            dialog.current?.close();
          }}
        >
          <label className="field">
            Monthly price in US dollars
            <input
              ref={amount}
              inputMode="decimal"
              value={text}
              aria-invalid={parsed === null}
              onChange={(e) => setText(e.target.value)}
            />
          </label>
          <p className="mut">
            {parsed === null
              ? "Enter 0 to 1,000,000 with up to two decimal places."
              : "This changes the draft only."}
          </p>
          <div className="row">
            <button
              type="submit"
              className="b pri"
              disabled={disabled || parsed === null}
            >
              Use amount
            </button>
            <button
              type="button"
              className="b"
              onClick={() => dialog.current?.close()}
            >
              Cancel
            </button>
          </div>
        </form>
      </dialog>
    </>
  );
}
