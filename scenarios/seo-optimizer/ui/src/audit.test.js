// [REQ:SEO-GUIDED]
import { test, expect, vi } from "vitest";
import { mountScenario } from "./test-utils/mountScenario.js";
import { pageURL, recordStore } from "./app/workspace.js";
import { crossing, spot } from "./app/art.js";

test("starts without a sample site or automatic network visit", async () => {
  const fetch = await mountScenario();
  expect(document.querySelector("h1").textContent).toBe(
    "Where should we start?",
  );
  expect(fetch).toHaveBeenCalledTimes(2);
  expect(document.querySelector(".hero9 svg")).toBeTruthy();
});
test("reports a workspace failure with a recovery action", async () => {
  await mountScenario({ failure: "PostgreSQL unavailable" });
  expect(document.body.textContent).toContain("PostgreSQL unavailable");
  expect(document.body.textContent).toContain("Try again");
});
test("renders captured page failures as text, keeping unavailable browser evidence distinct", async () => {
  const project = {
    id: "one",
    name: "School",
    url: "https://school.example/",
    goal: "Visit",
  };
  const capture = {
    url: project.url,
    observedAt: new Date().toISOString(),
    source: { status: "ok" },
    browser: { status: "unavailable" },
    checks: [
      { label: "<script>bad()</script>", status: "fail", detail: "noindex" },
    ],
  };
  await mountScenario({
    project,
    capture,
    tasks: [
      {
        id: "c",
        title: "Review visibility",
        description: "Search excluded",
        recommended: true,
      },
    ],
  });
  expect(
    document.querySelector("[role=checkbox]").getAttribute("aria-checked"),
  ).toBe("true");
  document.querySelector(".browserbtn10").click();
  expect(document.querySelector("main").textContent).toContain(
    "browser · unavailable",
  );
  expect(document.querySelector("main").textContent).toContain(
    "<script>bad()</script>",
  );
  expect(document.querySelector("main script")).toBeNull();
});
test("writes are revisioned and conflicts retain the last confirmed record", async () => {
  const request = vi
    .fn()
    .mockResolvedValueOnce({
      kind: "task",
      key: "key",
      revision: 1,
      data: { title: "one" },
    })
    .mockRejectedValueOnce(Error("conflict"));
  const c = recordStore({ id: "project" }, [], request);
  await c.save("task", "key", { title: "one" });
  await expect(c.save("task", "key", { title: "two" })).rejects.toThrow(
    "conflict",
  );
  expect(request.mock.calls[1][1].body.revision).toBe(1);
  expect(c.get("task", "key").title).toBe("one");
});
test("page addresses exclude credentials and active content", () => {
  expect(pageURL("site.example/page")).toBe("https://site.example/page");
  for (const raw of [
    "javascript:alert(1)",
    "https://user:pass@site.example",
    "file:///tmp",
  ])
    expect(() => pageURL(raw)).toThrow();
});
test("animated illustrations use independent SVG references", () => {
  expect(crossing()).not.toEqual(crossing());
  for (const name of ["goal", "connect", "check", "edit", "done"])
    expect(spot(name)).toContain("<svg");
});

const localProject = {
  id: "orchard",
  workspaceId: "orchard-owner",
  name: "Orchard",
  goal: "Reserve a crate",
  url: "https://orchard.example/",
};
test.each(["/strategy", "execution/latest"])(
  "keeps evidence accessible if %s is offline",
  async (failPath) => {
    await mountScenario({
      project: localProject,
      failure: "Temporarily offline",
      failPath,
    });
    expect(document.querySelector('[role="alert"]').textContent).toContain(
      "Temporarily offline",
    );
    expect(document.querySelector(".dock9")).toBeNull();
    document.querySelector(".traceRecovery .btn").click();
    expect(document.title).toMatch(/^Checks/);
  },
);
test("a denied project request does not leave a stale workspace mounted", async () => {
  await mountScenario({
    project: localProject,
    failure: "Sign in again",
    failPath: "/strategy",
    failStatus: 403,
  });
  expect(document.querySelector("header")).toBeNull();
  expect(document.querySelector("main").textContent).toContain("Sign in again");
});
test("keyboard task selection restores focus after updating the review", async () => {
  await mountScenario({
    project: localProject,
    tasks: [
      {
        id: "stock",
        title: "Check availability",
        description: "Verify the pickup date",
      },
    ],
  });
  const check = document.querySelector("[role=checkbox]");
  check.focus();
  check.click();
  expect(document.activeElement.dataset.focusKey).toBe("task-stock");
  expect(document.activeElement.getAttribute("aria-checked")).toBe("true");
});
test("draft setup resumes only within its workspace and does not store sensitive URLs", async () => {
  await mountScenario({ project: localProject });
  document.querySelector(".sample").click();
  const plan = [...document.querySelectorAll("button")].find(
    (el) => el.textContent === "Plan without a website",
  );
  plan.click();
  const page = document.querySelector("#page");
  page.value = "https://example.com/?access_token=secret";
  const aim = document.querySelector("#aim");
  aim.value = "Reserve a crate";
  aim.dispatchEvent(new Event("input"));
  const draft = sessionStorage.getItem("trace.setup.orchard-owner");
  expect(JSON.parse(draft).goal).toBe("Reserve a crate");
  expect(draft).not.toContain("secret");
  await mountScenario({
    project: { ...localProject, workspaceId: "different-owner" },
  });
  document.querySelector(".sample").click();
  expect(document.body.textContent).not.toContain("Continue setup");
  sessionStorage.clear();
});
