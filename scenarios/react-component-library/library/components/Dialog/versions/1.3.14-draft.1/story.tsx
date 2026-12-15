import { useState } from "react";
import {
  Dialog,
  DialogRoot,
  DialogContent,
  DialogHeader,
  DialogTitle,
  DialogDescription,
  DialogBody,
  DialogFooter,
  type DialogProps,
} from "./Dialog";
import type { OverlayActionList } from "@vrooli/react-component-library/OverlayActionBar/1";

type ActionArg = { id: string; label: string; primary?: boolean };
type HostedArgs = Omit<DialogProps, "open" | "onClose" | "actions"> & { actions?: ActionArg[] };

/** Holds the open state and callbacks story args cannot carry, so the dialog starts open and can close itself. */
export function Hosted({ args }: { args: HostedArgs }) {
  const { actions, ...rest } = args;
  const [open, setOpen] = useState(true);
  const handled = actions?.map((action) => ({ ...action, onSelect: () => setOpen(false) }));
  return (
    <Dialog
      {...rest}
      open={open}
      onClose={() => setOpen(false)}
      actions={handled as unknown as OverlayActionList}
    />
  );
}

/** The composition API: a custom header, scrollable body and fixed footer inside one surface. */
export function Compound() {
  const [open, setOpen] = useState(true);
  return (
    <DialogRoot open={open} onOpenChange={setOpen}>
      <DialogContent>
        <DialogHeader onClose={() => setOpen(false)}>
          <DialogTitle>Profile settings</DialogTitle>
          <DialogDescription>Choose how new runs should start.</DialogDescription>
        </DialogHeader>
        <DialogBody>
          <label>
            Profile name
            <input aria-label="Profile name" defaultValue="Default" />
          </label>
        </DialogBody>
        <DialogFooter>
          <button
            type="button"
            onClick={() => setOpen(false)}
            style={{
              maxInlineSize: "100%",
              overflow: "hidden",
              textOverflow: "ellipsis",
              whiteSpace: "nowrap",
            }}
          >
            Save profile
          </button>
        </DialogFooter>
      </DialogContent>
    </DialogRoot>
  );
}
