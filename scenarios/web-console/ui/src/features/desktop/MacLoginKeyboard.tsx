import { useId, useLayoutEffect, useRef, useState } from "react";
import { flushSync } from "react-dom";
import { CornerDownLeft, Delete, Keyboard } from "lucide-react";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";

const backspace = 0xff08;
const enter = 0xff0d;

// RFB uses X11 keysyms. Accept only a single printable character per touch.
function printable(value: string): number | undefined {
  const point = value.codePointAt(0);
  if (!point || point < 0x20 || (point >= 0x7f && point < 0xa0) ||
      (point >= 0xd800 && point <= 0xdfff) || String.fromCodePoint(point) !== value) return;
  return point <= 0xff ? point : 0x01000000 | point;
}

export function MacLoginKeyboard({ onKey }: { onKey: (keysym: number) => void }) {
  const [open, setOpen] = useState(false);
  const field = useRef<HTMLInputElement>(null);
  const id = useId();
  useLayoutEffect(() => {
    const input = field.current;
    if (!input) return;
    // Phone keyboards can send editing commands without a physical keydown.
    const edit = (event: InputEvent) => {
      if (event.inputType === "insertText") return;
      event.preventDefault();
      if (!event.isTrusted) return;
      if (event.inputType === "deleteContentBackward") onKey(backspace);
      if (event.inputType === "insertLineBreak") onKey(enter);
    };
    input.addEventListener("beforeinput", edit);
    return () => {
      input.removeEventListener("beforeinput", edit);
      input.value = "";
      input.blur();
    };
  }, [onKey, open]);

  return <>
    <IconButton type="button" aria-label="Keyboard" title="Keyboard" aria-expanded={open} aria-controls={open ? id : undefined}
      surface={open ? "solid" : "soft"} onClick={() => {
        // Focus must happen within the tap for iOS to show its keyboard.
        flushSync(() => { setOpen(!open); });
        field.current?.focus();
      }}><Keyboard aria-hidden /></IconButton>
    {open && <div className="mac-login-keys" id={id}>
      <input ref={field} type="password" data-private aria-label="Type on the Mac" placeholder="Type on the Mac"
        autoComplete="off" autoCorrect="off" autoCapitalize="none" spellCheck={false} inputMode="text" enterKeyHint="go"
        onPaste={(event) => { event.preventDefault(); }} onDrop={(event) => { event.preventDefault(); }}
        onInput={(event) => {
          const input = event.currentTarget;
          const native = event.nativeEvent;
          const key = printable(input.value);
          input.value = "";
          if (native.isTrusted && native instanceof InputEvent && native.inputType === "insertText" && key) onKey(key);
        }}
        onKeyDown={(event) => {
          if (event.key !== "Enter" && event.key !== "Backspace") return;
          event.preventDefault();
          if (event.isTrusted) onKey(event.key === "Enter" ? enter : backspace);
        }} />
      <IconButton type="button" aria-label="Backspace" title="Backspace" surface="soft"
        onPointerDown={(event) => { event.preventDefault(); }} onClick={(event) => { if (event.isTrusted) onKey(backspace); }}><Delete aria-hidden /></IconButton>
      <IconButton type="button" aria-label="Return" title="Return" surface="soft"
        onPointerDown={(event) => { event.preventDefault(); }} onClick={(event) => { if (event.isTrusted) onKey(enter); }}><CornerDownLeft aria-hidden /></IconButton>
    </div>}
  </>;
}
