import { useState } from "react";
import { CardShell } from "./CardShell";

type Args = StoryHarnessProps<{ children?: string }>;

const content = (args: Args["args"]) => args.children ?? "Scenario-owned card content";

// A card in a collection row: a named selection checkbox in the rail and an
// actions button, each its own control. The card itself is not a widget.
export function CardShellStory({ args }: Args) {
  const [selected, setSelected] = useState(false);
  return (
    <CardShell
      selectLabel="Select card"
      selection={{
        selectionMode: true,
        selected,
        onToggleSelect: () => setSelected((value) => !value),
      }}
      actionsSlot={
        <button type="button" aria-label="Card actions">
          ⋮
        </button>
      }
    >
      <span data-testid="card-shell-story-content">{content(args)}</span>
    </CardShell>
  );
}

// A purely pressable card: one control, so the whole card is the button.
export function PressableCardShellStory({ args }: Args) {
  const [pressed, setPressed] = useState(0);
  return (
    <CardShell onPress={() => setPressed((count) => count + 1)}>
      <span data-testid="card-shell-story-content">{content(args)}</span>
      <span>Pressed {pressed}</span>
    </CardShell>
  );
}

export function DisabledCardShellStory({ args }: Args) {
  return (
    <CardShell
      selectLabel="Select card"
      selection={{
        selectionMode: true,
        selected: false,
        disabled: true,
        disabledReason: "Limit reached",
      }}
    >
      <span data-testid="card-shell-story-content">{content(args)}</span>
    </CardShell>
  );
}
