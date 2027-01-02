import { Bot, Home, MessagesSquare, Radio, Settings, Users, type LucideIcon } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { AppShell, type AppShellNavItem } from "./AppShell";

type ItemArg = Omit<AppShellNavItem, "icon">;
type StoryArgs = {
  brand: string;
  items: ItemArg[];
  children: string;
  density?: "sidebar" | "rail";
  mobileNav?: "tabs" | "drawer" | "menu-tabs";
  mainMode?: "scroll" | "fill";
  header?: string;
  utility?: string;
};
type StoryProps = { args: StoryArgs };

/** Navigation icons are React nodes, which args cannot carry; the item id picks one. */
const icons: Record<string, LucideIcon> = {
  home: Home,
  threads: MessagesSquare,
  agents: Bot,
  people: Users,
  channels: Radio,
};

function withIcon(item: ItemArg): AppShellNavItem {
  const Icon = icons[item.id] ?? Settings;
  return { ...item, icon: <Icon aria-hidden="true" /> };
}

function ShellFor({ args }: StoryProps) {
  return (
    <AppShell
      {...args}
      items={args.items.map(withIcon)}
      onNavigate={() => undefined}
      testId="navigation.app-shell"
    />
  );
}

/** The shell with its icons and a no-op router adapter. */
export function Shell(props: StoryProps) {
  return <ShellFor {...props} />;
}

/** Right-to-left is inherited from an ancestor, so the specimen is the `dir` element. */
export function RightToLeft(props: StoryProps) {
  return (
    <div dir="rtl" data-testid="story-rtl">
      <ShellFor {...props} />
    </div>
  );
}

/** Observe the native event after React handles Skip, without suppressing it in the specimen. */
export function SkipActivation({ args }: StoryProps) {
  const host = useRef<HTMLDivElement>(null);
  const [navigations, setNavigations] = useState(0);
  const [activations, setActivations] = useState(0);
  const [defaultPrevented, setDefaultPrevented] = useState<boolean | null>(null);
  useEffect(() => {
    const observeSkip = (event: globalThis.MouseEvent) => {
      const target = event.target;
      if (
        target instanceof Element &&
        host.current?.contains(target) &&
        target.closest("[data-rcl-app-shell-skip]")
      ) {
        setDefaultPrevented(event.defaultPrevented);
        setActivations((count) => count + 1);
      }
    };
    document.addEventListener("click", observeSkip);
    return () => document.removeEventListener("click", observeSkip);
  }, []);
  return (
    <div ref={host}>
      <AppShell
        {...args}
        items={args.items.map(withIcon)}
        onNavigate={() => setNavigations((count) => count + 1)}
        testId="navigation.app-shell"
      >
        <p
          data-testid="story-skip-status"
          data-navigation-count={navigations}
          data-default-prevented={String(defaultPrevented)}
          data-skip-activations={activations}
        >
          Current page remains mounted.
        </p>
      </AppShell>
    </div>
  );
}
