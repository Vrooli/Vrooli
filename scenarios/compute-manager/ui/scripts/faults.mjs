/** What a person would trip over on the page as it stands: read, touch, contrast, and what axe knows. */
const LEAST_TARGET = 44;

function look(least) {
  const faults = [];
  const panel = [...document.querySelectorAll(".vc-layer:not([hidden]) .vc-dr")].at(-1);
  const root = panel ?? document.querySelector("#root");
  const edge = root.getBoundingClientRect();
  const short = (text) => text.trim().replace(/\s+/g, " ").slice(0, 40);
  if (document.documentElement.scrollWidth > innerWidth + 1) faults.push(`the page scrolls sideways by ${document.documentElement.scrollWidth - innerWidth}`);
  if (/undefined|NaN|\[object|\{\{/.test(root.innerText)) faults.push(`broken text: ${root.innerText.match(/.{0,20}(undefined|NaN|\[object|\{\{).{0,20}/)?.[0]}`);
  if (!panel && root.querySelectorAll("h1").length !== 1) faults.push(`${root.querySelectorAll("h1").length} main headings`);

  const hidden = (element) => element.closest("[aria-hidden=true], option, details:not([open]) > :not(summary)") !== null;
  const walker = document.createTreeWalker(root, NodeFilter.SHOW_TEXT);
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    const element = node.parentElement;
    if (!node.data.trim() || hidden(element) || element.closest(".vc-chips, .cm-skip")) continue;
    if (getComputedStyle(element).textOverflow === "ellipsis") continue;
    const range = document.createRange();
    range.selectNodeContents(node);
    for (const box of range.getClientRects()) {
      if (box.width < 2) continue;
      if (box.left < edge.left - 1 || box.right > edge.right + 1) faults.push(`off the side: ${short(node.data)}`);
      for (let parent = element; parent && parent !== root; parent = parent.parentElement) {
        const style = getComputedStyle(parent);
        if (style.overflowX !== "hidden" || style.overflowY === "auto") continue;
        const around = parent.getBoundingClientRect();
        if (box.right > around.right + 2 || box.left < around.left - 2 || box.bottom > around.bottom + 3) faults.push(`cut off: ${short(node.data)}`);
      }
    }
  }
  for (const control of root.querySelectorAll("button, a, select, input, summary, [role=slider]")) {
    const box = control.getBoundingClientRect();
    if (!box.width || hidden(control) || control.matches(".cm-skip")) continue;
    // A bar on the day track reaches past its own edge.
    const reach = Number.parseFloat(getComputedStyle(control, "::after").height) || 0;
    const wide = Number.parseFloat(getComputedStyle(control, "::after").width) || 0;
    if (Math.max(box.height, reach) < least - 0.5 || Math.max(box.width, wide) < least - 0.5) {
      faults.push(`small target ${Math.round(box.width)}x${Math.round(box.height)}: ${short(control.getAttribute("aria-label") ?? control.innerText ?? "")}`);
    }
  }
  const footer = panel?.querySelector("footer");
  if (footer && footer.getBoundingClientRect().bottom > edge.bottom + 1) faults.push("the panel's buttons are cut off");
  return faults;
}

export async function faultsOn(page, axe) {
  const faults = await page.evaluate(look, LEAST_TARGET);
  await page.evaluate(axe);
  const violations = await page.evaluate(async () => {
    const { violations: found } = await window.axe.run(document, { runOnly: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "best-practice"] });
    return found.flatMap((rule) => rule.nodes.slice(0, 3).map((node) => `axe ${rule.id}: ${node.target.join(" ")} ${node.any[0]?.data?.contrastRatio ?? ""}`));
  });
  return [...faults, ...violations];
}
