import { describe, expect, it, vi } from "vitest";
import { review, runView } from "./app/agent.js";

function workspace() {
  const actions = {};
  const c = {
    project: { id: "p", name: "Field guide", goal: "Find the trail" },
    tasks: [{ id: "go", title: "Find directions" }],
    api: vi.fn(),
    isCurrent: () => true,
    button(label, callback, cls, alt, attrs) {
      actions[label] = callback;
      return '<button '+(attrs || "")+'>'+label+'</button>';
    },
    modal(_, html) { document.body.innerHTML = html; },
  };
  return { c, actions };
}

// [REQ:SEO-EXECUTION]
describe("Protected agent handoff", () => {
  it("keeps the selection during sign-in and requires an explicit agent choice", async () => {
    const { c, actions } = workspace();
    c.api.mockResolvedValueOnce({ effects: ["draft"], signInUrl: "http://"+location.hostname+":28001/auth/login" })
      .mockResolvedValueOnce({ effects: ["draft", "agent"] });
    await review(c, c.tasks);
    const login = document.querySelector("a");
    expect(login.pathname).toBe("/auth/login");
    expect(login.target).toBe("_blank");
    document.getElementById("runNote").value = "Try a keyboard";
    await actions["Check agent access"]();
    expect(document.getElementById("runNote").value).toBe("Try a keyboard");
    expect(document.querySelectorAll('[aria-checked="false"]')).toHaveLength(1);
    expect(document.querySelector("a")).toBeNull();
    expect(c.api.mock.calls.map(([path]) => path)).toEqual(["/api/v1/execution/review", "/api/v1/execution/review"]);
  });
  it("never directs a local user to a different sign-in host", async () => {
    const { c } = workspace();
    c.api.mockResolvedValue({ effects: [], signInUrl: "http://outside.example:1234/auth/login" });
    await review(c, c.tasks);
    expect(document.querySelector("a")).toBeNull();
    expect(document.body.textContent).not.toContain("Start private work");
  });
  it("shows a reconciliation action without offering another launch", () => {
    const { c } = workspace();
    c.batch = { state:"reconciling", effects:["agent"], items:[{title:"Open directions",state:"running"}] };
    const html=runView(c);
    expect(html).toContain("Check progress");
    expect(html).not.toContain("Retry unfinished");
  });
});
