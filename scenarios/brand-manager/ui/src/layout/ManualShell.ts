/** The rail and bottom bar share the same route names. The active view
 * controls only the main pane, preserving keyboard focus in navigation. */
export function ManualShell(root: HTMLElement) {
  root.innerHTML = `<header class="top">
<button data-testid="app-title" class="logo" data-a="go:library" aria-label="Brand Manager, library"><svg viewBox="0 0 32 32" aria-hidden="true"><rect width="32" height="32" rx="7" fill="#17191b"/><path d="M8 8h16v7H8z" fill="#d3fb6a"/><path d="M8 17h7v7H8z" fill="#fff"/><circle cx="20.500" cy="20.500" r="3.500" fill="#ff7d4a"/></svg>Brand Manager</button>
<nav data-testid="desktop-nav" aria-label="Main"></nav>
<button class="sq" data-testid="library-search" data-a="search" data-t="Find" aria-label="Find anything"><svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="M11 4a7 7 0 1 0 0 14 7 7 0 0 0 0-14ZM20 20l-4-4"/></svg></button>
<button class="btn go" data-testid="brands-create-button" data-a="go:new">New brand</button>
<button class="sq hs" data-testid="settings-button" data-a="go:settings" data-t="Settings" aria-label="Settings"><svg class="i" viewBox="0 0 24 24" aria-hidden="true"><path d="M4 7h9M17 7h3M4 17h3M11 17h9M15 4.500v5M9 14.500v5"/></svg></button>
</header>
<aside id="save-notice" aria-label="Workspace changes" hidden></aside>
<main data-testid="manual-page" id="m" tabindex="-1"><p class="opening" role="status">Opening the brand library…</p></main>
<nav data-testid="phone-nav" class="bot" aria-label="Main, phone"></nav>
<dialog id="d"></dialog>
<div data-testid="save-message" id="toast" class="toast" role="status" hidden></div>
`;
  const desktop = root.querySelector(".top nav");
  const phone = root.querySelector(".bot");
  const settings = root.querySelector(".hs");
  if (!desktop || !phone || !settings) throw new Error("Missing navigation");
  const destinations = [
    ["library", "Library", "lib"],
    ["checks", "Checks", "eye"],
    ["new", "New", "plus"],
    ["activity", "Activity", "bell"],
    ["settings", "Settings", "gear"],
  ] as const;
  return (page: string, count: number, icon: (key: string) => string) => {
    const parent = ["brand", "files", "family"].includes(page)
      ? "library"
      : page === "result"
        ? "checks"
        : page;
    const current = page === "new" ? "library" : parent;
    for (const nav of [desktop, phone]) {
      const active = nav === desktop ? current : parent;
      if (!nav.childElementCount) {
        for (const [name, label, glyph] of destinations) {
          if (nav === desktop && (name === "new" || name === "settings"))
            continue;
          const button = document.createElement("button");
          button.dataset.a = "go:" + name;
          if (nav === phone) button.innerHTML = icon(glyph);
          button.append(label);
          if (name === "activity") {
            const badge = document.createElement("span");
            badge.className = "pip";
            button.append(badge);
          }
          nav.append(button);
        }
      }
      for (const button of nav.querySelectorAll("button")) {
        if (button.dataset.a === "go:" + active)
          button.setAttribute("aria-current", "page");
        else button.removeAttribute("aria-current");
      }
      const badge = nav.querySelector<HTMLElement>(".pip");
      if (badge) {
        badge.hidden = !count;
        badge.textContent = count ? String(count) : "";
      }
    }
    if (page === "settings") settings.setAttribute("aria-current", "page");
    else settings.removeAttribute("aria-current");
  };
}
