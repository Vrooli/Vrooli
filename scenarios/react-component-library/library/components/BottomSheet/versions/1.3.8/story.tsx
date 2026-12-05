import type { ComponentProps } from "react";
import { BottomSheet } from "./BottomSheet";

type StoryProps = { args: ComponentProps<typeof BottomSheet> };

/** Slot content is a React node, which args cannot carry. */
export function WithSubheader({ args }: StoryProps) {
  return (
    <BottomSheet
      {...args}
      subheader={
        <div role="tablist" aria-label="Targets">
          <button type="button" role="tab" aria-selected="true">
            People
          </button>
          <button type="button" role="tab" aria-selected="false">
            Links
          </button>
        </div>
      }
    />
  );
}

export function WithFooter({ args }: StoryProps) {
  return <BottomSheet {...args} footer={<button type="button">Send</button>} />;
}
