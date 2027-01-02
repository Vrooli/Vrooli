import { useRef, useState } from "react";

import { ResponsiveDialog, type ResponsiveDialogProps } from "./ResponsiveDialog";

/**
 * Typed text and focus belong to the caller's own input, so the specimen owns
 * the input and its value. The dialog must keep both across the sheet and card
 * presentations and across viewport changes.
 */
export function PreservedInput({ args }: { args: Omit<ResponsiveDialogProps, "children"> }) {
  const [value, setValue] = useState("Preserved value");
  const inputRef = useRef<HTMLInputElement>(null);
  return (
    <ResponsiveDialog {...args} initialFocusRef={inputRef}>
      <input
        ref={inputRef}
        aria-label="Pane name"
        value={value}
        onChange={(event) => setValue(event.target.value)}
      />
    </ResponsiveDialog>
  );
}
