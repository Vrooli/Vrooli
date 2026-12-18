import { onTestFinished } from "vitest";

// jsdom never matches the desktop breakpoint, even after changing innerWidth.
export function setDesktopViewport() {
  const matchMedia = window.matchMedia;
  window.matchMedia = (query) => {
    const media = matchMedia(query);
    return query === "(min-width: 1024px)" ? { ...media, matches: true } : media;
  };
  onTestFinished(() => {
    window.matchMedia = matchMedia;
  });
}
