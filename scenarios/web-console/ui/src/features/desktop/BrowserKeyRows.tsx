import { useState } from "react";
import { ToolbarKeyCap } from "../../components/toolbar/ToolbarKeyCap";

const shifted = Object.fromEntries(Array.from("`1234567890-=[]\\;',./", (key, i) =>
  [key, '~!@#$%^&*()_+{}|:"<>?'[i]]));
const labels: Record<string, string> = {
  Escape: "Esc", Backspace: "⌫", Enter: "↵", Delete: "Del", Shift: "⇧",
  Control: "Ctrl", ArrowLeft: "←", ArrowRight: "→", ArrowUp: "↑", ArrowDown: "↓",
  PageDown: "PgDn", PageUp: "PgUp",
};
const arrows = ["ArrowLeft", "ArrowUp", "ArrowDown", "ArrowRight"];
const desktop = [
  ["Toolbar", "Escape", ...Array.from({ length: 12 }, (_, i) => "F" + String(i + 1)), "Delete"],
  [..."`1234567890-=", "Backspace"],
  ["Tab", ..."qwertyuiop[]\\"],
  ["Caps", ..."asdfghjkl;'", "Enter"],
  ["Shift", ..."zxcvbnm,./", "ArrowUp", "End"],
  ["Control", "Alt", "Space", "Home", "PageUp", "PageDown", "ArrowLeft", "ArrowDown", "ArrowRight"],
];
const phone = [
  [..."1234567890"], [..."qwertyuiop"], [..."asdfghjkl"],
  ["Shift", ..."zxcvbnm", "Backspace"],
];
const symbols = [
  [..."`-=[]\\;',."], [..."~_+{}|:\"<>"], [..."!@#$%^&*()"],
  ["Home", "PageUp", "/", "?", "PageDown", "End", "Backspace"],
];

export function BrowserKeyRows({ compact, modifiers, toggle, press, onToolbar }: {
  onToolbar: () => void;
  compact: boolean;
  modifiers: string[];
  toggle: (key: string) => void;
  press: (key: string, repeating?: boolean) => void;
}) {
  const [caps, setCaps] = useState(false);
  const [punctuation, setPunctuation] = useState(false);
  const shift = modifiers.includes("Shift");
  const rows = compact ? [
    ["Toolbar", "Escape", "Tab", ...arrows, "Delete"],
    ...(punctuation ? symbols : phone),
    ["Control", "Alt", punctuation ? "ABC" : "#+=", "Space", "Enter"],
  ] : desktop;

  return <div dir="ltr" className="mx-auto flex max-w-4xl select-none flex-col gap-0.5">
    {rows.map((row, index) => (
      <div key={index} className="flex gap-0.5" style={{ paddingInline: compact && row === phone[2] ? "5%" : undefined }}>
        {row.map((key) => {
          const modifier = ["Control", "Alt", "Shift"].includes(key);
          const layer = key === "ABC" || key === "#+=";
          const value = /^[a-z]$/.test(key) && shift !== caps ? key.toUpperCase()
            : shift && (!compact || !punctuation) ? shifted[key] ?? key : key;
          const weight = key === "Toolbar" ? 2 : key === "Space" ? 5 : ["Backspace", "Enter", "Shift", "Caps", "Tab"].includes(key) ? 1.5 : 1;
          return <ToolbarKeyCap key={key} label={key === "Control" ? "Ctrl" : value}
            active={modifier ? modifiers.includes(key) : key === "Caps" ? caps : undefined}
            repeat={key === "Backspace" || key === "Delete" || arrows.includes(key)}
            style={{ flex: weight, minWidth: 0, padding: 0, minHeight: 0, height: "clamp(24px, 4dvh, 34px)", fontSize: key.length === 1 || arrows.includes(key) ? 15 : 12 }}
            className="touch-manipulation rounded-md"
            onPress={(repeating) => {
              if (key === "Toolbar") onToolbar();
              else if (key === "Caps") setCaps(!caps);
              else if (layer) setPunctuation(!punctuation);
              else if (modifier) toggle(key);
              else press(key === "Space" ? " " : value, repeating);
            }}>
            {labels[key] ?? value}
          </ToolbarKeyCap>;
        })}
      </div>
    ))}
  </div>;
}
