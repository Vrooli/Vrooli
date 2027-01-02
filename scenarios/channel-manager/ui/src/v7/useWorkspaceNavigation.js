import { useEffect } from "react";
import { nav } from "./shared";

export function route() {
  const key = location.hash.slice(2) || location.pathname.split("/").pop();
  return (
    [...nav.map(([name]) => name), "Settings"].find(
      (name) => name.toLowerCase() === key,
    ) || "Today"
  );
}

export function useWorkspaceNavigation({ first, page, stack, open, edit, visit, prefs }) {
  useEffect(() => {
    if (first) return;
    const fn = (e) => {
      if (document.querySelector("dialog[open]")) return;
      if ((e.metaKey || e.ctrlKey) && e.key === "k" && !stack.length) {
        e.preventDefault();
        open("search");
      }
      if (
        !/INPUT|TEXTAREA|SELECT/.test(e.target.tagName) &&
        !stack.length &&
        !e.ctrlKey &&
        !e.metaKey &&
        e.key === "n"
      )
        edit();
    };
    window.addEventListener("keydown", fn);
    return () => window.removeEventListener("keydown", fn);
  });
  useEffect(() => {
    const mq = matchMedia("(prefers-color-scheme:dark)");
    const apply = () => {
      document.documentElement.dataset.look =
        prefs.theme === "System"
          ? mq.matches
            ? "Dark"
            : "Light"
          : prefs.theme;
      document.documentElement.dataset.still = prefs.still ? "yes" : "no";
    };
    apply();
    mq.addEventListener("change", apply);
    return () => mq.removeEventListener("change", apply);
  }, [prefs.theme, prefs.still]);
  useEffect(() => {
    const navigate = () => visit(route());
    window.addEventListener("hashchange", navigate);
    return () => window.removeEventListener("hashchange", navigate);
  });
  useEffect(() => {
    if (page !== "Profile" && route() !== page)
      history.replaceState(null, "", "#/" + page.toLowerCase());
  }, [page]);
}
