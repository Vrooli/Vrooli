import { Button } from "@vrooli/react-component-library/Button/2";
import { useState, type ComponentProps } from "react";
import { ButtonGroup } from "./ButtonGroup";

export function ButtonGroupStory({ args }: StoryHarnessProps<ComponentProps<typeof ButtonGroup>>) {
  return (
    <ButtonGroup {...args}>
      <Button variant="secondary">Save draft</Button>
      <Button iconName="arrowEnd">Publish</Button>
    </ButtonGroup>
  );
}

export const Default = ButtonGroupStory;

export function Segmented({ args }: StoryHarnessProps<ComponentProps<typeof ButtonGroup>>) {
  const [view, setView] = useState<"grid" | "sidebar">("sidebar");
  return (
    <ButtonGroup {...args}>
      <Button
        variant="ghost"
        shape="square"
        size="lg"
        data-view="grid"
        aria-pressed={view === "grid"}
        onClick={() => setView("grid")}
      >
        Grid
      </Button>
      <Button
        variant="ghost"
        shape="square"
        size="lg"
        aria-pressed={view === "sidebar"}
        onClick={() => setView("sidebar")}
      >
        Sidebar
      </Button>
    </ButtonGroup>
  );
}

type GroupProps = StoryHarnessProps<ComponentProps<typeof ButtonGroup>>;

export function Toolbar({ args }: GroupProps) {
  return (
    <ButtonGroup {...args}>
      <Button shape="square" variant="secondary" size="sm" iconName="search">
        Search
      </Button>
      <Button shape="square" variant="secondary" size="sm" iconName="arrowEnd">
        Open
      </Button>
      <Button shape="square" variant="ghost" size="icon" iconName="menu" aria-label="More tools">
        {null}
      </Button>
    </ButtonGroup>
  );
}

export function Narrow({ args }: GroupProps) {
  return (
    <ButtonGroup {...args}>
      <Button variant="secondary">Save as template</Button>
      <Button variant="secondary">Export settings</Button>
      <Button>Apply changes</Button>
    </ButtonGroup>
  );
}

export function Disabled({ args }: GroupProps) {
  return (
    <ButtonGroup {...args}>
      <Button variant="secondary">Review changes</Button>
      <Button disabled>Approve</Button>
    </ButtonGroup>
  );
}

export function Pending({ args }: GroupProps) {
  return (
    <ButtonGroup {...args}>
      <Button variant="secondary">Cancel</Button>
      <Button pending pendingLabel="Publishing…">
        Publish
      </Button>
    </ButtonGroup>
  );
}
