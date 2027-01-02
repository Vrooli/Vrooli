import { describe, expect, it } from "vitest";
import { renderWithProviders } from "../../../test-utils";
import { ActivityFeed } from "./ActivityFeed";
import type { ActivityView } from "../../../shared/controllers/activityController";

const items: ActivityView[] = [
  {
    id: "activity-search",
    title: "Search completed",
    description: "Indexed 14 matching documents",
    metaLabel: "query: incident response • collection: runbooks",
    statusLabel: "Completed",
    tone: "good",
    timestampLabel: "2m ago",
  },
  {
    id: "activity-healing",
    title: "Healing job failed",
    statusLabel: "Failed",
    tone: "poor",
    timestampLabel: "15m ago",
  },
  {
    id: "activity-sync",
    title: "Catalog sync running",
    description: "Refreshing scenario metadata",
    metaLabel: "source: local catalog",
    statusLabel: "Running",
    tone: "medium",
    timestampLabel: "1h ago",
  },
];

describe("ActivityFeed", () => {
  it("renders activity entries in the supplied order with their labels and tone styles", () => {
    const { container } = renderWithProviders(<ActivityFeed items={items} />);

    const titles = Array.from(container.querySelectorAll(".ko-card .font-semibold"));
    expect(titles.map((title) => title.textContent)).toEqual([
      "Search completed",
      "Healing job failed",
      "Catalog sync running",
    ]);

    expect(container).toHaveTextContent("Indexed 14 matching documents");
    expect(container).toHaveTextContent("query: incident response • collection: runbooks");
    expect(container).toHaveTextContent("2m ago");
    expect(container).toHaveTextContent("15m ago");
    expect(container).toHaveTextContent("1h ago");

    expect(container.querySelector(".ko-pill-good")).toHaveTextContent("Completed");
    expect(container.querySelector(".ko-warning-pill-error")).toHaveTextContent("Failed");
    expect(container.querySelector(".ko-warning-pill-warning")).toHaveTextContent("Running");
  });

  it("omits optional description and metadata when an entry has neither", () => {
    const { container } = renderWithProviders(<ActivityFeed items={items.slice(1, 2)} />);

    expect(container).toHaveTextContent("Healing job failed");
    expect(container).toHaveTextContent("Failed");
    expect(container.querySelectorAll(".ko-card .ko-subtle")).toHaveLength(0);
  });

  it("shows the empty-feed guidance when there is no recent activity", () => {
    const { container } = renderWithProviders(<ActivityFeed items={[]} />);

    expect(container).toHaveTextContent("No recent activity yet.");
    expect(container).toHaveTextContent("Run a search or start a healing job to populate the feed.");
    expect(container.querySelectorAll(".ko-card")).toHaveLength(0);
  });
});
