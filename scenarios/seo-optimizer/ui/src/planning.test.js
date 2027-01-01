// [REQ:SEO-EDITORIAL]
import { expect, it, vi } from "vitest";
import { arrange, views } from "./app/planning.js";
import { esc } from "./app/workspace.js";

it("carries delays through dependencies and across month boundaries", () => {
  const tasks = [
    { id: "a", day: "2028-02-28" },
    { id: "b", day: "2028-02-29", after: "a", target: "2028-03-04" },
    { id: "c", day: "2028-03-02", after: "b" },
  ];
  const result = arrange(tasks, { ...tasks[0], day: "2028-03-01" });
  expect(result.map((t) => t.day)).toEqual([
    "2028-03-01",
    "2028-03-02",
    "2028-03-04",
  ]);
  expect(result[1].target).toBe("2028-03-06");
  expect(tasks[1].day).toBe("2028-02-29");
  tasks[1].receipt = "reviewed";
  expect(() => arrange(tasks, { ...tasks[0], day: "2028-03-01" })).toThrow(
    /Reopen/,
  );
});

function setup() {
  const actions = [];
  const data = {};
  const ctx = {
    route: "Planner",
    project: {
      id: "test",
      url: "https://example.org/",
      name: "Flower shop",
      goal: "Book a visit",
    },
    esc,
    action: (fn) => actions.push(fn) - 1,
    get: (kind, key) => data[key],
    list: () => [{ key: "board", revision: 1 }],
    save: vi.fn(async (kind, key, v) => {
      data[key] = v;
    }),
    modal: (title, html) => {
      document.body.innerHTML = html;
    },
    go: (r) => {
      ctx.route = r;
      ctx.render();
    },
    close: vi.fn(),
    render: () => {
      document.body.innerHTML = views[ctx.route](ctx);
    },
    api: vi.fn(),
    toast: vi.fn(),
    addTask: vi.fn(),
  };
  ctx.render();
  const click = async (text) => {
    const el = [...document.querySelectorAll("button")].find((x) =>
      x.textContent.includes(text),
    );
    expect(el, text).toBeTruthy();
    await actions[el.dataset.action]({}, el);
  };
  return { ctx, click, data };
}

it("saves a brief, shows the same page on the calendar, and waits for explicit owner handoff", async () => {
  const { ctx, click, data } = setup();
  expect(document.querySelectorAll(".stop")).toHaveLength(6);
  await click("Add to plan");
  await click("New page");
  for (const [name, value] of Object.entries({
    title: "<img src=x>",
    path: "/flowers",
    question: "Which flowers?",
    proof: "List the species",
  }))
    document.querySelector("[name=" + name + "]").value = value;
  await click("Save brief");
  expect(data.board.tasks).toHaveLength(1);
  await click("Calendar");
  expect(document.querySelectorAll(".date7")).toHaveLength(42);
  expect(document.querySelector(".chip7").textContent).toContain("<img src=x>");
  expect(document.querySelector("img")).toBeNull();
  await click("Editorial");
  await click("Calendar");
  await click("Reserve review time");
  expect(ctx.api).not.toHaveBeenCalled();
  ctx.api.mockResolvedValueOnce({ State: "waiting_for_owner", Placements: [] });
  await click("Ask Personal Planner");
  expect(ctx.api).toHaveBeenCalledWith("/api/v1/planning", {
    method: "POST",
    body: {
      project: "test",
      task: data.board.tasks[0].id,
      revision: 1,
      action: "reserve",
    },
  });
  expect(data.board.tasks[0].review.State).toBe("waiting_for_owner");
  await click("Story");
  await click("Prepare article");
  document.querySelector("textarea").value = "Spring flowers";
  await click("Save revision");
  await click("Send to Content Desk");
  expect(ctx.api).toHaveBeenCalledTimes(1);
  ctx.api.mockResolvedValueOnce({ id: "draft1" });
  await click("Create private draft");
  expect(data.board.tasks[0].desk.id).toBe("draft1");
  await click("Channels");
  ctx.api.mockResolvedValueOnce({
    accounts: [{ p: "Website", h: "Flower shop", mode: "Ready" }],
    revision: 55,
    zone: "UTC",
  });
  await click("Check campaign");
  expect(document.body.textContent).toContain("Add publication target");
});
