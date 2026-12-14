import { useId, useRef, useState } from "react";
import { ArrowDown, ArrowLeft, ArrowRight, ArrowUp, Circle, Gamepad2, House, Minus, Plus, Tv, Undo2, VolumeX, X } from "lucide-react";
import { Button } from "@vrooli/react-component-library/Button/2";
import { IconButton } from "@vrooli/react-component-library/IconButton/3";
import type { DeviceControllerAction, TVRemoteProfile } from "./workspaceTargetAPI";
import { usePhysicalGamepad } from "./usePhysicalGamepad";
import "./FloatingTVRemote.css";

const directions = [
  { id: "up", Icon: ArrowUp, position: "col-start-2 row-start-1" },
  { id: "left", Icon: ArrowLeft, position: "col-start-1 row-start-2" },
  { id: "select", Icon: Circle, position: "col-start-2 row-start-2" },
  { id: "right", Icon: ArrowRight, position: "col-start-3 row-start-2" },
  { id: "down", Icon: ArrowDown, position: "col-start-2 row-start-3" },
] as const;

const volume = [
  { id: "volume-up", Icon: Plus },
  { id: "volume-down", Icon: Minus },
  { id: "mute", Icon: VolumeX },
] as const;

const shortcuts = [{ id: "back", Icon: Undo2 }, { id: "home", Icon: House }] as const;

interface FloatingTVRemoteProps {
  targetKey: string;
  profile: TVRemoteProfile;
  available: boolean;
  onAction: (kind: DeviceControllerAction, physical?: boolean) => void;
}

export function FloatingTVRemote({ targetKey, profile, available, onAction }: FloatingTVRemoteProps) {
  const [open, setOpen] = useState(true);
  const [gamepadsOpen, setGamepadsOpen] = useState(false);
  const focusToggle = useRef(false);
  const remoteId = useId();
  const gamepadId = useId();
  const labels = new Map(profile.actions.map(({ id, label }) => [id, label]));
  const gamepad = usePhysicalGamepad({
    targetKey, enabled: open && available, allowedActionIds: profile.actions.map(({ id }) => id),
    onAction: (kind) => onAction(kind, true),
  });
  const toggle = (expanded: boolean) => {
    focusToggle.current = true;
    setOpen(expanded);
  };

  return (
    <div className="wc-tv-remote" data-open={open} onKeyDown={(event) => {
      if (event.key !== "Escape" || !open) return;
      event.preventDefault();
      event.stopPropagation();
      toggle(false);
    }}>
      {!open && <Button type="button" variant="secondary" size="sm" aria-expanded={false} aria-controls={remoteId}
        ref={(element) => {
          if (element && focusToggle.current) {
            focusToggle.current = false;
            element.focus();
          }
        }} onClick={() => toggle(true)}>
        <Tv className="size-4" aria-hidden="true" /> TV remote
      </Button>}
      <nav id={remoteId} aria-label="TV remote" hidden={!open} className="wc-tv-remote-panel rounded-2xl border border-wc-default bg-wc-surface-raised shadow-xl">
        <div className="flex shrink-0 items-center gap-1.5 border-b border-wc-default px-2.5 py-1">
          <span className="min-w-0 flex-1 truncate text-sm font-semibold text-wc-text-primary" title={profile.name}>{profile.name}</span>
          {gamepad.supported && <IconButton type="button" size="xs" surface="ghost" selected={Boolean(gamepad.attached)}
            aria-label="Physical gamepad" aria-expanded={gamepadsOpen} aria-controls={gamepadId}
            onClick={() => setGamepadsOpen(!gamepadsOpen)}><Gamepad2 aria-hidden="true" /></IconButton>}
          <IconButton type="button" size="xs" surface="ghost" aria-label="Hide TV remote" ref={(element) => {
            if (element && open && focusToggle.current) {
              focusToggle.current = false;
              element.focus();
            }
          }} onClick={() => toggle(false)}><X aria-hidden="true" /></IconButton>
        </div>
        <div className="min-h-0 overflow-y-auto overscroll-contain p-2.5">
          <div className="grid grid-cols-[1fr_auto] items-start gap-2">
            {directions.some(({ id }) => labels.has(id)) && <div role="group" aria-label="Direction pad" className="grid grid-cols-[repeat(3,auto)] justify-center gap-0.5 rounded-2xl bg-wc-surface-input p-1">
              {directions.map(({ id, Icon, position }) => labels.has(id) && (
                <IconButton key={id} type="button" size="md" surface={id === "select" ? "solid" : "ghost"}
                  className={position} disabled={!available} aria-label={labels.get(id)!} onClick={() => onAction(id)}><Icon aria-hidden="true" /></IconButton>
              ))}
            </div>}
            {volume.some(({ id }) => labels.has(id)) && <div role="group" aria-label="Volume" className="grid gap-0.5 rounded-2xl bg-wc-surface-input p-1">
              <span className="self-center text-center text-[10px] font-medium text-wc-text-secondary" aria-hidden="true">Volume</span>
              {volume.map(({ id, Icon }) => labels.has(id) && (
                <IconButton key={id} type="button" size="md" surface="ghost" disabled={!available} aria-label={labels.get(id)!}
                  onClick={() => onAction(id)}><Icon aria-hidden="true" /></IconButton>
              ))}
            </div>}
          </div>
          {shortcuts.some(({ id }) => labels.has(id)) && <div className="mt-2 flex gap-2">
            {shortcuts.map(({ id, Icon }) => labels.has(id) && (
              <Button key={id} type="button" size="sm" variant="secondary" className="min-w-0 flex-1" disabled={!available}
                onClick={() => onAction(id)}><span className="inline-flex items-center gap-1.5"><Icon className="size-4" aria-hidden="true" />{labels.get(id)}</span></Button>
            ))}
          </div>}
          {gamepad.supported && <div id={gamepadId} hidden={!gamepadsOpen} className="mt-2 border-t border-wc-default pt-2">
            {gamepad.attached ? <div className="flex flex-wrap items-center justify-between gap-1">
              <span className="min-w-0 break-all text-xs text-wc-text-secondary">{gamepad.attached.id}</span>
              <Button type="button" size="sm" variant="secondary" onClick={gamepad.detach}>Detach gamepad</Button>
            </div> : gamepad.gamepads.length ? <div className="grid gap-1">
              {gamepad.gamepads.map(({ index, id }) => (
                <Button key={index} type="button" size="sm" variant="secondary" className="h-auto justify-start whitespace-normal break-all text-left"
                  onClick={() => gamepad.attach(index)}>{id}</Button>
              ))}
            </div> : <p className="text-xs text-wc-text-secondary">Connect a gamepad and press a button to find it.</p>}
          </div>}
        </div>
      </nav>
    </div>
  );
}
