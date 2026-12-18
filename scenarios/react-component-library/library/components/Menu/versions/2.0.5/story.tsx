import type { ReactNode } from "react";
import { Menu, MenuParts, type MenuProps } from "./Menu";

type StoryProps = { args: Omit<MenuProps, "children"> };

/** Menu is a compound component: the trigger and its content are one fixture. */
function Actions({ args, children }: StoryProps & { children?: ReactNode }) {
  return (
    <Menu {...args}>
      <MenuParts.Trigger aria-label="Open workspace actions">Workspace actions</MenuParts.Trigger>
      <MenuParts.Content aria-label="Workspace actions">{children}</MenuParts.Content>
    </Menu>
  );
}

export function Workspace({ args }: StoryProps) {
  return (
    <Actions args={args}>
      <MenuParts.Label>Workspace</MenuParts.Label>
      <MenuParts.Item shortcut="Enter">Open workspace</MenuParts.Item>
      <MenuParts.Item shortcut="I">Invite collaborator</MenuParts.Item>
      <MenuParts.Separator />
      <MenuParts.CheckboxItem checked>Keep sidebar open</MenuParts.CheckboxItem>
    </Actions>
  );
}

export function Empty({ args }: StoryProps) {
  return <Actions args={args} />;
}

export function LongLabels({ args }: StoryProps) {
  return (
    <Actions args={args}>
      <MenuParts.Item shortcut="Shift+Alt+Enter">
        Move every selected scenario into the archived workspace and notify all collaborators
        release-2026-11-26-rollout-summary-0123456789abcdef0123456789abcdef
      </MenuParts.Item>
      <MenuParts.Item>Cancel</MenuParts.Item>
    </Actions>
  );
}

export function Density({ args }: StoryProps) {
  return (
    <Actions args={args}>
      <MenuParts.Label>Density</MenuParts.Label>
      <MenuParts.RadioItem checked>Comfortable</MenuParts.RadioItem>
      <MenuParts.RadioItem>Compact</MenuParts.RadioItem>
    </Actions>
  );
}

export function WithSubmenu({ args }: StoryProps) {
  return (
    <Actions args={args}>
      <MenuParts.Item>Open workspace</MenuParts.Item>
      <MenuParts.Submenu label="Share">
        <MenuParts.Item>Copy link</MenuParts.Item>
        <MenuParts.Item>Invite collaborator</MenuParts.Item>
      </MenuParts.Submenu>
    </Actions>
  );
}
