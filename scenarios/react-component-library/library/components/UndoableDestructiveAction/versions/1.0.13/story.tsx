import {
  UndoableDestructiveAction,
  type UndoableDestructiveActionProps,
} from "./UndoableDestructiveAction";

type StoryProps = {
  args: Omit<UndoableDestructiveActionProps, "onDelete" | "onUndo">;
  log: (name: string, ...eventArgs: unknown[]) => void;
};

/** The delete and undo callbacks cannot be args; the specimen logs them. */
export function Action({ args, log }: StoryProps) {
  return (
    <UndoableDestructiveAction
      {...args}
      onDelete={() => log("delete")}
      onUndo={() => log("undo")}
    />
  );
}
