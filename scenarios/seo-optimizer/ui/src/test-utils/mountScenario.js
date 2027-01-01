import { readFileSync } from "node:fs";
import { vi } from "vitest";
export async function mountScenario({
  project,
  capture,
  tasks = [],
  failure,
  failPath,
  failStatus = 503,
} = {}) {
  document.body.innerHTML = new DOMParser().parseFromString(
    readFileSync("index.html", "utf8"),
    "text/html",
  ).body.innerHTML;
  history.replaceState(null, "", "/");
  localStorage.clear();
  const pop = document.querySelector("dialog");
  pop.close = () => pop.removeAttribute("open");
  pop.showModal = () => pop.setAttribute("open", "");
  vi.stubGlobal("scrollTo", vi.fn());
  const fetch = vi.fn(async (path) => {
    const response = (data, status = 200) =>
      new Response(JSON.stringify(data), { status });
    if (failure && (!failPath || path.includes(failPath)))
      return response({ error: failure }, failStatus);
    if (path === "./api/v1/projects")
      return response({ projects: project ? [project] : [], deleted: [] });
    if (path.startsWith("./api/v1/settings"))
      return response({ account: { zone: "UTC" }, policy: { alerts: {} } });
    if (path === "./api/v1/projects/" + project?.id)
      return response({
        project,
        records: capture ? [{ data: capture, kind: "capture" }] : [],
      });
    if (path.endsWith("/strategy")) return response({ tasks });
    if (path.includes("execution/latest")) return response({}, 404);
    throw Error("Unexpected request " + path);
  });
  vi.stubGlobal("fetch", fetch);
  vi.resetModules();
  await import("../app/script.js");
  await vi.waitFor(() => {
    if (document.querySelector("[aria-busy=true]"))
      throw Error("still loading");
  });
  return fetch;
}
