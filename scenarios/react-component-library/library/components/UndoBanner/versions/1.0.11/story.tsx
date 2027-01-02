import {
  UndoManagerProvider,
  type UndoStatus,
} from "@vrooli/react-component-library/UndoManager/1";
import { UndoBanner } from "./UndoBanner";

type Args = StoryHarnessProps<{ title?: string; detail?: string; status?: UndoStatus }>;

const noop = () => undefined;

/** One banner in the given status, as the manager would hold it. */
export function Banner({ args }: Args) {
  return (
    <UndoManagerProvider
      initialRecords={[
        {
          title: args.title ?? "Scenario archived",
          detail: args.detail ?? "It can be restored for a few seconds.",
          status: args.status ?? "available",
          error: args.status === "error" ? "The restore request failed." : undefined,
          successMessage: "Scenario restored",
          undo: noop,
        },
      ]}
    >
      <UndoBanner />
    </UndoManagerProvider>
  );
}
