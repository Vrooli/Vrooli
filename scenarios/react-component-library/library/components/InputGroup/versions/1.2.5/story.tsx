import { Input } from "@vrooli/react-component-library/Input/1";
import { Textarea } from "@vrooli/react-component-library/Textarea/1";
import { InputGroup, type InputGroupProps } from "./InputGroup";

type StoryArgs = Omit<InputGroupProps, "children" | "className" | "style" | "testId">;

type StoryProps = { args: StoryArgs };

const SendGlyph = () => (
  <svg
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth="2"
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden
  >
    <path d="M3.7 3a.5.5 0 0 0-.68.63l2.84 7.63a2 2 0 0 1 0 1.4L3.02 20.3a.5.5 0 0 0 .68.63l18-8.5a.5.5 0 0 0 0-.9z" />
    <path d="M6 12h16" />
  </svg>
);

const ExpandGlyph = () => (
  <svg
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    strokeWidth="2"
    strokeLinecap="round"
    strokeLinejoin="round"
    aria-hidden
  >
    <path d="M15 3h6v6" />
    <path d="M9 21H3v-6" />
    <path d="m21 3-7 7" />
    <path d="m3 21 7-7" />
  </svg>
);

/** A group around one text field, the smallest thing a group can wrap. */
export function Field({ args }: StoryProps) {
  return (
    <InputGroup {...args}>
      <Input aria-label="Message" placeholder="Message" />
    </InputGroup>
  );
}

/** A group with nothing in it, which the component still has to hold open. */
export function EmptyGroup({ args }: StoryProps) {
  return <InputGroup {...args}>{null}</InputGroup>;
}

/** The same field holding a value with no break opportunity. */
export function LongValue({ args }: StoryProps) {
  return (
    <InputGroup {...args}>
      <Input
        aria-label="Message"
        defaultValue="https://registry.internal.example.com/v2/aurora/components/forms/input-group/manifests/sha256-9f86d081884c7d659a2feaa0c55ad015a3bf4f1b2b0b822cd15d6c15b0f00a08"
      />
    </InputGroup>
  );
}

/** A leading adornment and a joined trailing segment: the launcher shape. */
export function Launcher({ args }: StoryProps) {
  return (
    <InputGroup {...args}>
      <InputGroup.Adornment side="leading">$</InputGroup.Adornment>
      <InputGroup.Field>
        <Input aria-label="Command" defaultValue="claude --resume" disabled={args.disabled} />
      </InputGroup.Field>
      <InputGroup.Segment
        side="trailing"
        emphasis="solid"
        aria-label="Launch"
        disabled={args.disabled}
      >
        Launch
      </InputGroup.Segment>
    </InputGroup>
  );
}

/** Two actions on one growing field, each anchored to its own corner. */
export function Composer({ args }: StoryProps) {
  return (
    <InputGroup {...args}>
      <InputGroup.Field>
        <Textarea aria-label="Draft" rows={3} defaultValue={"one\ntwo\nthree"} />
      </InputGroup.Field>
      <InputGroup.Action align="start">
        <button type="button" aria-label="Expand">
          <ExpandGlyph />
        </button>
      </InputGroup.Action>
      <InputGroup.Action align="end">
        <button type="button" aria-label="Send">
          <SendGlyph />
        </button>
      </InputGroup.Action>
    </InputGroup>
  );
}
