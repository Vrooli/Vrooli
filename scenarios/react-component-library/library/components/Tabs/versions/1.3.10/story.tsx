import { Button } from "@vrooli/react-component-library/Button/2";
import { NotificationBadge } from "@vrooli/react-component-library/NotificationBadge/1";
import { Icon } from "@vrooli/react-component-library/Icon/1";
import { useState } from "react";
import { Tabs, type TabsProps } from "./Tabs";

const SECTIONS = ["Sessions", "Workspace", "Input", "Output", "Shortcuts", "Defaults", "Links"];

/** The default rendered anatomy: a short strip that fits its container. */
export function Default({
  args,
}: StoryHarnessProps<Pick<TabsProps, "density" | "variant" | "mode">>) {
  return <Tabs {...args} ariaLabel="Sections" items={["Sessions", "Workspace", "Input"]} />;
}

/**
 * More tabs than fit: the strip scrolls horizontally in place instead of
 * wrapping into rows and growing the surface around it.
 */
export function Overflowing() {
  return (
    <div style={{ inlineSize: 320 }}>
      <Tabs ariaLabel="Sections" items={SECTIONS} defaultActive="Links" />
    </div>
  );
}

/** Icons and badges sit inside the trigger without displacing the label. */
export function WithIconsAndBadges() {
  return (
    <Tabs
      ariaLabel="Sections"
      items={[
        {
          id: "sessions",
          label: "Sessions",
          badge: 3,
          icon: <Icon name="menu" size="sm" />,
        },
        {
          id: "workspace",
          label: "Workspace",
          icon: <Icon name="arrowEnd" size="sm" />,
        },
      ]}
    />
  );
}

/** A controlled strip renders the panel its caller selects. */
export function ControlledWithPanels({
  args,
}: StoryHarnessProps<Pick<TabsProps, "density" | "variant" | "mode">>) {
  const [active, setActive] = useState("workspace");
  return (
    <Tabs
      {...args}
      ariaLabel="Sections"
      active={active}
      onChange={setActive}
      items={[
        { id: "sessions", label: "Sessions" },
        { id: "workspace", label: "Workspace" },
      ]}
      panels={{
        sessions: <p>Session settings</p>,
        workspace: <p>Workspace settings</p>,
      }}
    />
  );
}

/** A caller may route its own automation selectors onto individual tabs. */
export function CustomItemTestIds() {
  return (
    <Tabs
      ariaLabel="Sections"
      items={["Sessions", "Workspace"]}
      itemTestId={(item) => `settings-tab-${item.toLowerCase()}`}
    />
  );
}

/** Dense secondary navigation without the primary-navigation underline. */
export function Compact({
  args,
}: StoryHarnessProps<Pick<TabsProps, "density" | "variant" | "mode">>) {
  return (
    <Tabs
      {...args}
      ariaLabel="Change filters"
      items={["All", "From agents", "Staged", "Conflicts"]}
      active="All"
    />
  );
}

/** Mutually-exclusive modes presented as one contained control. */
export function Segmented({
  args,
}: StoryHarnessProps<Pick<TabsProps, "density" | "variant" | "mode">>) {
  return (
    <Tabs {...args} ariaLabel="View modes" items={["Diff", "Full diff", "Source"]} active="Diff" />
  );
}

/** A real narrow navigation rail: labels stay on one row and the selected item is brought into view. */
export function ResponsiveNavigation() {
  return (
    <div
      style={{
        boxSizing: "border-box",
        inlineSize: 296,
        maxInlineSize: "100%",
        padding: 12,
        background: "var(--color-surface-raised)",
        borderRadius: "var(--radius-panel)",
      }}
    >
      <Tabs
        ariaLabel="Workspace sections"
        items={["Overview", "Activity", "Access", "Integrations", "Audit history", "Preferences"]}
        defaultActive="Preferences"
      />
    </div>
  );
}

export function KeyboardNavigation() {
  return (
    <Tabs
      ariaLabel="Run sections"
      items={["Overview", "Events", "Artifacts"]}
      panels={{
        Overview: <p>Run summary</p>,
        Events: <p>Recent events</p>,
        Artifacts: <p>Generated artifacts</p>,
      }}
    />
  );
}

export function RightToLeft() {
  return (
    <div dir="rtl" style={{ inlineSize: "17rem", maxInlineSize: "100%" }}>
      <Tabs
        ariaLabel="أقسام مساحة العمل"
        items={["نظرة عامة", "النشاط", "الأذونات", "عمليات التكامل", "الإعدادات"]}
        defaultActive="نظرة عامة"
      />
    </div>
  );
}

export function LongSegmentedLabels() {
  return (
    <div style={{ inlineSize: "17rem", maxInlineSize: "100%" }}>
      <Tabs
        ariaLabel="Compare changes"
        density="compact"
        variant="segmented"
        items={["Summary", "Side-by-side comparison", "Source"]}
        defaultActive="Source"
      />
    </div>
  );
}

export function NotificationCount() {
  return (
    <Tabs
      ariaLabel="Message center"
      items={[
        {
          id: "inbox",
          label: (
            <NotificationBadge
              value={3}
              tone="neutral"
              style={{ paddingInlineEnd: "var(--space-lg)" }}
            >
              Inbox<span className="rcl-visually-hidden"> (3 unread)</span>
            </NotificationBadge>
          ),
        },
        { id: "archived", label: "Archived" },
      ]}
      panels={{
        inbox: <p>Unread messages</p>,
        archived: <p>Archived messages</p>,
      }}
    />
  );
}

export function Empty() {
  return (
    <div style={{ minBlockSize: 1 }}>
      <Tabs ariaLabel="Workspace sections" items={[]} />
    </div>
  );
}

export function One() {
  return (
    <Tabs
      ariaLabel="Report sections"
      items={["Summary"]}
      panels={{ Summary: <p>Report summary</p> }}
    />
  );
}

export function Many() {
  return <Tabs ariaLabel="Workspace sections" items={SECTIONS} defaultActive="Output" />;
}

function MealPlanner({
  plan,
  longLabels = false,
}: {
  plan: "saved" | "empty" | "draft";
  longLabels?: boolean;
}) {
  const [view, setView] = useState("meals");
  const [status, setStatus] = useState(plan);
  const labels = longLabels
    ? ["Geplante Mahlzeiten", "Nährstoffübersicht", "Zubereitungszeit und Kosten"]
    : ["Meals", "Nutrition", "Time & cost"];
  const saveAction = status === "draft" && (
    <Button size="lg" onClick={() => setStatus("saved")}>
      Save plan
    </Button>
  );
  return (
    <div style={{ inlineSize: "min(100%, 20rem)", overflowWrap: "anywhere" }}>
      <Tabs
        ariaLabel={longLabels ? "Planansicht" : "Plan view"}
        active={view}
        onChange={setView}
        items={[
          { id: "meals", label: labels[0] },
          { id: "nutrition", label: labels[1] },
          { id: "time-cost", label: labels[2] },
        ]}
        panels={{
          meals:
            status === "empty" ? (
              <div>
                <p>No saved meals this week.</p>
                <Button size="lg" onClick={() => setStatus("draft")}>
                  Plan my week
                </Button>
              </div>
            ) : (
              <div>
                <ul
                  style={{ marginBlock: "var(--space-xs)", paddingInlineStart: "var(--space-lg)" }}
                >
                  {(longLabels
                    ? [
                        "Apfel-Walnuss-Joghurt",
                        "Kichererbsensalat mit Zitrone",
                        "Rauchiges Bohnenchili",
                      ]
                    : ["Apple & walnut yogurt", "Lemon chickpea salad", "Smoky bean chili"]
                  ).map((meal) => (
                    <li key={meal}>{meal}</li>
                  ))}
                </ul>
                {saveAction}
              </div>
            ),
          nutrition: (
            <div>
              <p>{longLabels ? "Tagesübersicht" : "Daily nutrition"}</p>
              {saveAction}
            </div>
          ),
          "time-cost": (
            <div>
              <p>{longLabels ? "47 Minuten Zubereitungszeit" : "47 minutes hands-on"}</p>
              {saveAction}
            </div>
          ),
        }}
      />
    </div>
  );
}

export function PlannerSavedWeek() {
  return <MealPlanner plan="saved" />;
}

export function PlannerEmptyWeek() {
  return <MealPlanner plan="empty" />;
}

export function PlannerUnsavedDraft() {
  return <MealPlanner plan="draft" />;
}

export function PlannerTranslatedLabels() {
  return <MealPlanner plan="saved" longLabels />;
}
