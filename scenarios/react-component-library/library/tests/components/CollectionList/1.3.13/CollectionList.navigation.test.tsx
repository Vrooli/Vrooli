import { expect, it, vi } from "vitest";
import { fireEvent, screen } from "@testing-library/react";
import { renderWithProviders } from "../../../../../ui/src/test-utils";
import { CollectionList } from "../../../../components/CollectionList/versions/1.3.13/CollectionList";
import stories from "../../../../components/CollectionList/versions/1.3.13/story.json";
import { Collection } from "../../../../components/CollectionList/versions/1.3.13/story";

it("keeps the current record while navigating and opens the cursor record", () => {
  const items = [
    {
      id: "a",
      title: "Draft",
      description: "Review changes",
      meta: "Yesterday",
    },
    { id: "b", title: "Release", description: "Verify build", meta: "Today" },
  ];
  const onOpen = vi.fn();
  const { container } = renderWithProviders(
    <CollectionList
      label="Tasks"
      items={items}
      appearance="rows"
      currentKey="a"
      onOpen={onOpen}
    />,
  );
  expect(screen.getByText("Yesterday")).toHaveAttribute(
    "data-rcl-collection-meta",
  );
  expect(screen.getByText("Review changes")).toHaveAttribute(
    "data-rcl-collection-description",
  );
  const list = container.querySelector<HTMLElement>(
    "[data-rcl-collection-container]",
  )!;
  list.focus();
  fireEvent.keyDown(list, { key: "ArrowDown" });
  expect(onOpen).not.toHaveBeenCalled();
  expect(container.querySelector('[aria-current="true"]')).toHaveTextContent(
    "Draft",
  );
  fireEvent.keyDown(list, { key: "Enter" });
  expect(onOpen).toHaveBeenCalledTimes(1);
  expect(onOpen).toHaveBeenCalledWith(items[1]);
});

it.each([
  ["rows", true, undefined, "preview"],
  ["rows", false, undefined, "full"],
  ["rows", true, "full", "full"],
  ["cards", true, undefined, "full"],
] as const)("uses %s with open=%s and override=%s to choose %s descriptions", (appearance, open, override, expected) => {
  const description = "Long transcript text ".repeat(40);
  const items = [{ id: "a", title: "Workspace", description }];
  renderWithProviders(
    <CollectionList
      label="Conversations"
      items={items}
      appearance={appearance}
      descriptionDisplay={override}
      onOpen={open ? vi.fn() : undefined}
    />,
  );
  expect(screen.getByRole("region", { name: "Conversations" })).toHaveAttribute(
    "data-rcl-collection-description-display",
    expected,
  );
  expect(screen.getByText(description.trim())).toBeInTheDocument();
});

it.each([true, false])("keeps group labels outside activatable rows and counts filtered records (virtual=%s)", virtualize => {
  const items = [
    { id: "a", title: "Select reader", project: "Console" },
    { id: "b", title: "Select packet", project: "Hub" },
    { id: "c", title: "Select archive", project: "Console" },
    { id: "d", title: "Excluded", project: "Console" },
  ];
  const onOpen = vi.fn();
  const { container } = renderWithProviders(
    <CollectionList items={items} groupBy="project" label="Sessions" virtualize={virtualize}
      height={420} searchFields={["title"]} query="select" onOpen={onOpen} />,
  );
  const headings = screen.getAllByRole("heading");
  expect(headings.map(el => el.textContent)).toEqual(["Console2", "Hub1"]);
  expect(headings[0]?.closest("[data-rcl-collection-key]")).toBeNull();
  fireEvent.click(headings[0]!);
  expect(onOpen).not.toHaveBeenCalled();
  expect(Array.from(container.querySelectorAll("[data-rcl-collection-key]"), el => el.getAttribute("data-rcl-collection-key"))).toEqual(["a", "c", "b"]);
  const list = container.querySelector<HTMLElement>("[data-rcl-collection-container]")!;
  list.focus();
  fireEvent.keyDown(list, { key: "ArrowDown" });
  fireEvent.keyDown(list, { key: "Enter" });
  expect(onOpen).toHaveBeenCalledWith(items[2]);
});

it.each([true, false])("separates matching project names without changing keyboard order (virtual=%s)", virtualize => {
  const items = [
    { id: "a", title: "One", project: "/one/app" },
    { id: "b", title: "Two", project: "/two/app" },
    { id: "c", title: "Three", project: "/one/app" },
    { id: "d", title: "Four", project: "/one/tools" },
  ];
  const onOpen = vi.fn();
  const { container } = renderWithProviders(
    <CollectionList items={items} label="Projects" virtualize={virtualize} height={500}
      groupBy={row => ({ key: row.project, label: row.project.split("/").pop()!, qualifiedLabel: row.project })}
      onOpen={onOpen} />,
  );
  expect(screen.getAllByRole("heading").map(el => el.textContent)).toEqual(["/one/app2", "/two/app1", "tools1"]);
  const list = container.querySelector<HTMLElement>("[data-rcl-collection-container]")!;
  list.focus();
  fireEvent.keyDown(list, { key: "ArrowDown" });
  fireEvent.keyDown(list, { key: "Enter" });
  expect(onOpen).toHaveBeenCalledWith(items[2]);
});

it.each(["grouped", "structure-hosted", "structure-list", "appearance-cards", "description-full", "description-preview", "one"])(
  "verifies the actual row structure of the %s catalog example", id => {
    const story = stories.stories.find(entry => entry.id === id)!;
    const { container } = renderWithProviders(
      <Collection args={story.args as Parameters<typeof Collection>[0]["args"]} />,
    );
    for (const check of story.expect) {
      if (check.kind === "count" && "selector" in check && check.selector) {
        expect(container.querySelectorAll(check.selector)).toHaveLength(Number(check.value));
      }
    }
    if (id === "grouped") {
      expect(screen.getAllByRole("heading").map(el => el.textContent)).toEqual(["Web Console2", "Notification Hub1"]);
      expect(Array.from(container.querySelectorAll("[data-rcl-collection-key]"), el =>
        el.getAttribute("data-rcl-collection-key"))).toEqual(["archive", "reader", "queue"]);
    }
  },
);
