import { i18n } from "../i18n";
import { strings } from "../consts/strings";

/** Keep the status readable by assistive technology while the shell controls
 * depend on the editor code and library data. */
export async function openEditor(load: () => Promise<void>) {
  const main = document.querySelector("main") ?? document.body;
  const controls = document.querySelectorAll<HTMLElement>("header,.bot");
  const status = main.querySelector("[role=status]");
  if (status) status.textContent = i18n.t(strings.app.loading);
  for (const element of controls) element.inert = true;
  main.setAttribute("aria-busy", "true");
  try {
    await load();
    for (const element of controls) element.inert = false;
  } catch (error: unknown) {
    const panel = document.createElement("section");
    panel.className = "opening";
    panel.setAttribute("role", "alert");
    const heading = document.createElement("h1");
    heading.textContent = i18n.t(strings.app.error);
    const detail = document.createElement("p");
    detail.textContent =
      error instanceof Error ? error.message : i18n.t(strings.app.retry);
    const retry = document.createElement("button");
    retry.className = "btn go";
    retry.textContent = i18n.t(strings.app.retry);
    retry.onclick = () => location.reload();
    panel.append(heading, detail, retry);
    main.replaceChildren(panel);
    retry.focus();
    console.error(error);
  } finally {
    main.removeAttribute("aria-busy");
  }
}

// A late module may finish downloading after the recovery view is visible.
// It cannot start an editor until the caller receives the module.
export async function loadEditor<T>(asset: Promise<T>, timeoutMs = 30_000) {
  let deadline: ReturnType<typeof setTimeout> | undefined;
  const stall = new Promise<never>((_, reject) => {
    deadline = setTimeout(
      () => reject(new Error(i18n.t(strings.app.slow))),
      timeoutMs,
    );
  });
  try {
    return await Promise.race([
      stall,
      asset.catch(() => {
        throw new Error(
          "Could not load the editor. Check your connection and retry.",
        );
      }),
    ]);
  } finally {
    clearTimeout(deadline);
  }
}
