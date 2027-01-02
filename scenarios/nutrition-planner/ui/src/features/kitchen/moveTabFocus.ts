import type { KeyboardEvent } from "react";

export function moveTabFocus<T extends string>(event: KeyboardEvent<HTMLButtonElement>, items: readonly T[], selected: T, select: (item: T) => void, prefix: string) {
  const current = items.indexOf(selected);
  const inlineStep = event.currentTarget.closest("[dir]")?.getAttribute("dir") === "rtl" ? -1 : 1;
  let next = current;
  if (event.key === "ArrowRight") next = (current + inlineStep + items.length) % items.length;
  else if (event.key === "ArrowLeft") next = (current - inlineStep + items.length) % items.length;
  else if (event.key === "ArrowDown") next = (current + 1) % items.length;
  else if (event.key === "ArrowUp") next = (current + items.length - 1) % items.length;
  else if (event.key === "Home") next = 0;
  else if (event.key === "End") next = items.length - 1;
  else return;
  event.preventDefault();
  const item = items[next];
  if (!item) return;
  select(item);
  document.getElementById(`${prefix}${item}`)?.focus();
}

