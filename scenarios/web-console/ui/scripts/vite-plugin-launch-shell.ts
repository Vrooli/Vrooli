import { readFileSync } from "node:fs";
import type { Plugin } from "vite";
import launchProfiles from "../src/launch-profiles.json";

export default function launchShellPlugin(): Plugin {
  return {
    name: "aquila-launch-shell",
    transformIndexHtml: {
      order: "pre",
      handler: (html) => html
        .replace("<!-- aquila:launch-styles -->", `<style>${readFileSync(new URL("../src/launch-screen.css", import.meta.url), "utf8")}</style>`)
        .replace("<!-- aquila:launch-identity -->", readFileSync(new URL("../src/launch-screen.html", import.meta.url), "utf8"))
        .replace("<!-- aquila:startup-images -->", launchProfiles.flatMap(({ width, height, scale }) => ["portrait", "landscape"].map((orientation) => {
          const w = orientation === "portrait" ? width : height, h = orientation === "portrait" ? height : width;
          return `<link rel="apple-touch-startup-image" href="./public/launch/${String(w * scale)}x${String(h * scale)}.png" media="(device-width: ${String(width)}px) and (device-height: ${String(height)}px) and (-webkit-device-pixel-ratio: ${String(scale)}) and (orientation: ${orientation})">`;
        })).join("\n")),
    },
  };
}
