/**
 * @libraryId react-component-library:HomeScreenGuide
 * @displayName Home Screen Guide
 * @description Visual iPhone and Android instructions for installing a web app without browser controls.
 * @version 1.0.4
 * @tags []
 * @warning Managed by React Component Library. Preserve this header when editing adopted copies.
 */
import { useRef, useState } from "react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Stack } from "@vrooli/react-component-library/Stack/1";
import { Inline } from "@vrooli/react-component-library/Inline/1";

export type PhonePlatform = "ios" | "android";

export function phonePlatform(ua: string, touchPoints = 0): PhonePlatform | undefined {
  if (/Android/i.test(ua)) return "android";
  if (/iPhone|iPad|iPod/i.test(ua) || (/Macintosh/.test(ua) && touchPoints > 1)) return "ios";
}

import { Tabs } from "@vrooli/react-component-library/Tabs/1";

export function HomeScreenGuide({
  initialPlatform,
  appName = "this app",
}: {
  initialPlatform?: PhonePlatform;
  appName?: string;
}) {
  const detected =
    typeof navigator === "undefined"
      ? undefined
      : phonePlatform(navigator.userAgent, navigator.maxTouchPoints);
  return (
    <Tabs
      variant="segmented"
      ariaLabel="Phone type"
      defaultActive={initialPlatform ?? detected ?? "ios"}
      items={[
        { id: "ios", label: "iPhone & iPad" },
        { id: "android", label: "Android" },
      ]}
      panels={{
        ios: <Walkthrough ios app={appName} />,
        android: <Walkthrough ios={false} app={appName} />,
      }}
    />
  );
}

function Walkthrough({ ios, app }: { ios: boolean; app: string }) {
  const [step, set] = useState(0);
  const [dragX, setDragX] = useState(0);
  const start = useRef<{
    id: number;
    x: number;
    y: number;
    axis: "horizontal" | "vertical" | null;
    at: number;
  } | null>(null);
  const swipeThreshold = 64;
  const steps = ios
    ? [
        [
          "Share from Safari",
          "Open " +
            (app || "this app") +
            " in Safari. Tap Share. If it’s hidden, open the ••• menu first.",
        ],
        [
          "Add to Home Screen",
          "Scroll down the share sheet and tap Add to Home Screen. If it’s missing, look in Edit Actions.",
        ],
        [
          "Open without the address bar",
          "Turn on Open as Web App if shown, then tap Add. Launch from the new Home Screen icon.",
        ],
      ]
    : [
        [
          "Open the Chrome menu",
          "Open " + (app || "this app") + " in Chrome. Tap the three dots in the upper right.",
        ],
        [
          "Add to Home screen",
          "Tap Add to Home screen, then choose Install. A shortcut may still open a browser tab.",
        ],
        [
          "Confirm installation",
          "Tap Install to confirm. Open the new icon from your Home screen.",
        ],
      ];
  const last = step === steps.length - 1;
  const endPointer = (clientX: number, clientY: number) => {
    const from = start.current;
    start.current = null;
    if (!from) return;
    const dx = clientX - from.x;
    const dy = clientY - from.y;
    const elapsed = Math.max(1, Date.now() - from.at);
    const quickFlick = Math.abs(dx) >= 28 && Math.abs(dx) / elapsed > 0.55;
    const horizontalSwipe =
      from.axis === "horizontal" &&
      (Math.abs(dx) >= swipeThreshold || quickFlick) &&
      Math.abs(dx) > Math.abs(dy) * 1.15;
    if (horizontalSwipe && !(dx > 0 && step === 0) && !(dx < 0 && last)) {
      set((current) => Math.max(0, Math.min(steps.length - 1, current - Math.sign(dx))));
    }
    setDragX(0);
  };

  return (
    <Stack gap="lg" style={{ paddingBlockStart: "var(--space-lg)", overflowWrap: "anywhere" }}>
      <Stack
        gap="md"
        data-testid="home-screen-guide-swipe-region"
        style={{ touchAction: "pan-y pinch-zoom", overflow: "hidden" }}
        onPointerDown={(e) => {
          if (e.pointerType === "mouse" && e.button !== 0) return;
          start.current = {
            id: e.pointerId,
            x: e.clientX,
            y: e.clientY,
            axis: null,
            at: Date.now(),
          };
          setDragX(0);
          if (typeof e.currentTarget.setPointerCapture === "function")
            e.currentTarget.setPointerCapture(e.pointerId);
        }}
        onPointerMove={(e) => {
          const from = start.current;
          if (!from || from.id !== e.pointerId) return;
          const dx = e.clientX - from.x;
          const dy = e.clientY - from.y;
          if (!from.axis && Math.max(Math.abs(dx), Math.abs(dy)) >= 8)
            from.axis = Math.abs(dx) > Math.abs(dy) ? "horizontal" : "vertical";
          if (from.axis !== "horizontal") return;
          const atEdge = (dx > 0 && step === 0) || (dx < 0 && last);
          setDragX(atEdge ? dx * 0.35 : dx);
        }}
        onPointerCancel={() => {
          start.current = null;
          setDragX(0);
        }}
        onPointerUp={(e) => {
          if (
            typeof e.currentTarget.hasPointerCapture === "function" &&
            e.currentTarget.hasPointerCapture(e.pointerId)
          )
            e.currentTarget.releasePointerCapture(e.pointerId);
          endPointer(e.clientX, e.clientY);
        }}
      >
        <div
          data-testid="home-screen-guide-carousel-viewport"
          style={{ overflow: "hidden", inlineSize: "100%" }}
        >
          <div
            data-testid="home-screen-guide-carousel-track"
            data-drag-x={dragX}
            style={{
              display: "flex",
              inlineSize: `${steps.length * 100}%`,
              transform: `translate3d(calc(-${(step * 100) / steps.length}% + ${dragX}px), 0, 0)`,
              transition: dragX === 0 ? "transform 220ms cubic-bezier(0.22, 1, 0.36, 1)" : "none",
              willChange: "transform",
            }}
          >
            {steps.map(([title, description], index) => (
              <div
                key={title}
                aria-hidden={index !== step}
                style={{ flex: `0 0 ${100 / steps.length}%`, minInlineSize: 0 }}
              >
                <BrowserDetail ios={ios} step={index} app={app} />
                <Stack
                  gap="xs"
                  aria-live={index === step ? "polite" : undefined}
                  aria-atomic={index === step ? "true" : undefined}
                  style={{ minBlockSize: "6lh" }}
                >
                  <strong>{title}</strong>
                  <span>{description}</span>
                </Stack>
              </div>
            ))}
          </div>
        </div>
      </Stack>
      <Inline align="center" style={{ justifyContent: "space-between" }} gap="xs">
        <Button type="button" variant="secondary" disabled={!step} onClick={() => set(step - 1)}>
          Back
        </Button>
        <Stack gap="xs" align="center">
          <small>
            {step + 1} of {steps.length}
          </small>
          <svg width="54" height="7" aria-hidden="true">
            {steps.map(([name], i) => (
              <rect
                key={name}
                x={i * 19}
                width="16"
                height="6"
                rx="3"
                fill="currentColor"
                opacity={i === step ? 1 : 0.25}
              />
            ))}
          </svg>
        </Stack>
        <Button
          type="button"
          variant={last ? "secondary" : "primary"}
          onClick={() => set(last ? 0 : step + 1)}
        >
          {last ? "Replay" : "Next"}
        </Button>
      </Inline>
    </Stack>
  );
}

// Cropped native controls are illustrations, never interactive targets.
function BrowserDetail({ ios, step, app }: { ios: boolean; step: number; app: string }) {
  const blue = ios ? "#007aff" : "#0b57d0";
  const name = app.length > 19 ? app.slice(0, 18) + "…" : app || "Web app";
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 340 192"
      width="100%"
      style={{ maxWidth: 440, alignSelf: "center" }}
      fontFamily={ios ? "-apple-system,system-ui" : "Roboto,system-ui"}
      fontSize="15"
      fill="#202124"
    >
      <rect width="340" height="192" rx="22" fill={ios ? "#dbe5f2" : "#d3e3fd"} />
      {step === 0 ? (
        <>
          <rect x="14" y="18" width="312" height="156" rx="19" fill="white" />
          <rect
            x="30"
            y={ios ? 90 : 32}
            width={ios ? 280 : 222}
            height="38"
            rx="19"
            fill="#edf2f8"
          />
          <text x="64" y={ios ? 115 : 57}>
            {name}
          </text>
          <path
            d={ios ? "M34 43h98 M34 63h196" : "M34 102h98 M34 122h196 M34 142h162"}
            stroke="#e1e8f1"
            strokeWidth="9"
            strokeLinecap="round"
          />
          {ios ? (
            <g
              stroke={blue}
              strokeWidth="2"
              fill="none"
              strokeLinecap="round"
              strokeLinejoin="round"
            >
              <path d="M54 142l-8 8 8 8 M101 142l8 8-8 8 M224 143q8-3 16 0v15q-8-3-16 0z M232 143v13 M280 143h14v14h-14z M284 139h14v14" />
              <circle cx="170" cy="149" r="20" fill="#e3f1ff" />
              <path d="M166 146h-5v14h18v-14h-5 M170 152v-15m-5 5 5-5 5 5" />
            </g>
          ) : (
            <>
              <rect
                x="260"
                y="42"
                width="17"
                height="18"
                rx="4"
                fill="none"
                stroke="#202124"
                strokeWidth="2"
              />
              <circle cx="301" cy="51" r="19" stroke={blue} strokeWidth="2" fill="#e8f0fe" />
              {[44, 51, 58].map((y) => (
                <circle key={y} cx="301" cy={y} r="2.1" />
              ))}
            </>
          )}
        </>
      ) : step === 1 ? (
        <>
          <rect
            x="22"
            y="15"
            width="296"
            height="162"
            rx={ios ? 18 : 12}
            fill={ios ? "white" : "#f8fafd"}
          />
          <rect
            x="29"
            y="72"
            width="282"
            height="48"
            rx="12"
            fill="#e5f0ff"
            stroke={blue}
            strokeWidth="2"
          />
          <g transform={ios ? "translate(58 0)" : "translate(0 0)"}>
            <text x="26" y="49">
              {ios ? "Add to Reading List" : "Find in page"}
            </text>
            <text x="26" y="101" fontWeight="600">
              Add to Home {ios ? "Screen" : "screen"}
            </text>
            <text x="26" y="153">
              {ios ? "Add Bookmark" : "Desktop site"}
            </text>
          </g>
          <g transform="translate(278 0)" stroke="#202124" strokeWidth="1.7" fill="none">
            <rect x="-9" y="87" width="18" height="18" rx="4" />
            <path d="M-5 96H5 M0 91v10" />
            <path
              d={
                ios
                  ? "M-7 139H7v18l-7-5-7 5z M-5 45h10"
                  : "M-10 140h20v13h-20z M0 153v4m-6 0h12 M4 48l6 6"
              }
            />
            <circle cx="-2" cy="43" r="6" />
            {ios && <circle cx="10" cy="43" r="6" />}
          </g>
        </>
      ) : (
        <>
          <rect x="17" y="14" width="306" height="164" rx="24" fill={ios ? "#f4f4f8" : "#f8fafd"} />
          <text x={ios ? 170 : 40} textAnchor={ios ? "middle" : "start"} y="49" fontWeight="600">
            {ios ? "Add to Home Screen" : "Install app?"}
          </text>
          <rect x="39" y="67" width="39" height="39" rx="10" fill="#12243a" />
          <path d="M48 80l7 6-7 6m10 0h10" fill="none" stroke="#dbfa62" strokeWidth="3" />
          <text x="90" y="92">
            {name}
          </text>
          {ios ? (
            <>
              <rect x="264" y="27" width="50" height="32" rx="16" fill={blue} />
              <text x="275" y="49" fill="white">
                Add
              </text>
              <rect x="29" y="119" width="282" height="46" rx="13" fill="white" />
              <text x="42" y="148">
                Open as Web App
              </text>
              <rect x="250" y="127" width="49" height="30" rx="15" fill="#34c759" />
              <circle cx="284" cy="142" r="13" fill="white" />
            </>
          ) : (
            <>
              <text x="142" y="148" fill={blue}>
                Cancel
              </text>
              <rect x="210" y="122" width="90" height="40" rx="20" fill={blue} />
              <text x="233" y="148" fill="white">
                Install
              </text>
            </>
          )}
        </>
      )}
    </svg>
  );
}
