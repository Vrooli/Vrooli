import type { ComponentProps } from "react";
import { EditableResource } from "./EditableResource";

type Args = Omit<ComponentProps<typeof EditableResource>, "renderEditor" | "onSave">;

/**
 * EditableResource takes its editor and its save handler as functions, which
 * JSON args cannot carry. The specimen supplies one text field bound to the
 * draft and a save that succeeds, and forwards every other prop from args.
 */
export function Editable({ args }: { args: Args }) {
  return (
    <EditableResource
      {...args}
      renderEditor={({ draft, setDraft }) => (
        <label>
          Name
          <input
            value={typeof draft.name === "string" ? draft.name : ""}
            onChange={(event) => setDraft({ ...draft, name: event.target.value })}
          />
        </label>
      )}
      onSave={() => undefined}
    />
  );
}
