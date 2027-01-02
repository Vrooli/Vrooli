/**
 * @libraryId react-component-library:HomeScreenGuide
 * @displayName Home Screen Guide
 * @description Visual iPhone and Android instructions for installing a web app without browser controls.
 * @version 1.0.0
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { Inline } from "@vrooli/react-component-library/Inline/1";

export type PhonePlatform = "ios" | "android";

export function phonePlatform(ua: string, touchPoints = 0): PhonePlatform | undefined {
  if (/Android/i.test(ua)) return "android";
  if (/iPhone|iPad|iPod/i.test(ua) || (/Macintosh/.test(ua) && touchPoints > 1)) return "ios";
}

/** A visual key to the native browser controls. All instructions remain readable without SVG. */
export function HomeScreenGuide({
  initialPlatform,
  appName = "this app",
}: {
  initialPlatform?: PhonePlatform;
  appName?: string;
}) {
  const [platform, select] = useState(
    initialPlatform ??
      (typeof navigator !== "undefined"
        ? phonePlatform(navigator.userAgent, navigator.maxTouchPoints)
        : undefined) ??
      "ios",
  );
  const ios = platform === "ios";
  return (
    <Stack gap="1rem" style={{ overflowWrap: "anywhere", minWidth: 0 }}>
      <Inline gap="0.5rem" aria-label="Phone type" role="group">
        {(["ios", "android"] as const).map((p) => (
          <Button
            key={p}
            type="button"
            aria-pressed={platform === p}
            variant={platform === p ? "primary" : "secondary"}
            onClick={() => select(p)}
          >
            {p === "ios" ? "iPhone & iPad" : "Android"}
          </Button>
        ))}
      </Inline>
      <Stack gap="0.75rem" aria-live="polite">
        <span>
          Open {appName} in {ios ? "Safari" : "Chrome"} on your phone.
        </span>
        <svg
          viewBox="0 0 324 148"
          width="100%"
          style={{ maxWidth: 390 }}
          aria-hidden="true"
          fill="currentColor"
          fontSize="14"
        >
          <rect width="324" height="148" rx="20" opacity=".06" />
          <rect x="12" y="12" width="300" height="36" rx="18" opacity=".09" />
          {ios ? (
            <path
              d="M34 31v-13m-5 5 5-5 5 5m-10 4h-3v13h16V27h-3"
              fill="none"
              stroke="currentColor"
              strokeWidth="1.8"
            />
          ) : (
            [23, 30, 37].map((y) => <circle key={y} cx="34" cy={y} r="2" />)
          )}
          <text x="56" y="35">
            {ios ? "Share" : "More"}
          </text>
          <path
            d="M26 62h16v16H26zM30 70h8m-4-4v8"
            stroke="currentColor"
            fill="none"
            strokeWidth="1.6"
          />
          <text x="56" y="75">
            Add to Home Screen
          </text>
          <path d="M24 92h276" stroke="currentColor" opacity=".16" />
          <text x="26" y="124">
            {ios ? "Open as Web App" : "Install app"}
          </text>
          {ios ? (
            <g>
              <rect x="250" y="105" width="48" height="28" rx="14" fill="#248647" />
              <circle cx="284" cy="119" r="11" fill="white" />
            </g>
          ) : (
            <path d="m275 118 6 6 12-13" fill="none" stroke="currentColor" strokeWidth="2" />
          )}
        </svg>
        <span>
          {ios
            ? "Tap Share (under More on some iPhones), then Add to Home Screen. If missing, scroll to Edit Actions and add it."
            : "Tap ⋮, then Add to Home screen. Choose Install if offered. A shortcut may still open a browser tab."}
        </span>
        <strong>
          {ios ? "Turn on Open as Web App if shown, then tap Add." : "Tap Install to confirm."}
        </strong>
        <span>
          Launch from the new icon. If the address bar stays visible, check the install option and
          add it again.
        </span>
      </Stack>
    </Stack>
  );
}
