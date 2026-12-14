import { useEffect, useRef, useState, type ReactNode } from "react";
import { useLocation } from "react-router-dom";
import { AmbientDisplayShell, type AmbientDisplayShellProps } from "./AmbientDisplayShell";
import { ExperienceSurface } from "@vrooli/react-component-library/ExperienceSurface/1";
import { INK_LABELS, InkSwatch } from "@vrooli/react-component-library/ProvenanceInk/0";
import { useBoardController, useBoardProgress, type SamplesMode } from "../lib/boardContext";
import "./AmbientShellMobile.css";
import { Button as RclButton } from "@vrooli/react-component-library/Button/2";
import { Select as RclSelect } from "@vrooli/react-component-library/Select/1";
import { Table } from "@vrooli/react-component-library/Table/1";

interface AmbientShellProps {
  theme: string;
  /** Room title in the eyebrow. */
  title: string;
  /** Position line under the title: "ROOM 2 OF 6" or a surface name. */
  position: string;
  /** Right-hand eyebrow content: source availability dots. */
  status?: ReactNode;
  /** Shown bottom-right whenever illustrative readings are on screen in mark mode. */
  legend?: boolean;
  children: ReactNode;
}

/**
 * Full-bleed, zero idle chrome. The only persistent elements are the cycle
 * rail at the top edge and the eyebrow; controls reveal on input and fade.
 */
export function AmbientShell({ theme, title, position, status, legend = false, children }: AmbientShellProps) {
  const board = useBoardController();
  const legendContent = legend && board.samples === "mark" ? (
    <ExperienceSurface surfaceId="legend" as="div" data-testid="room-legend" className="cc-legend" state="static" aria-label="Provenance legend">
      {(["solid", "dimmed", "hollow", "dotted"] as const).map((ink) => <span key={ink} className="cc-legend-item"><InkSwatch ink={ink} />{INK_LABELS[ink]}</span>)}
    </ExperienceSurface>
  ) : null;
  return (
    <CycledDisplayShell theme={theme} title={title} position={position} status={status} legend={legendContent} samples={board.samples} paused={board.paused} beatIndex={board.beatIndex} beatCount={board.beatDurations.length} beatDurations={board.beatDurations} onBeatSelect={board.selectBeat}>
      {children}
      <ControlBar />
      {board.helpVisible ? <HelpOverlay /> : null}
      <div className={board.transitioning ? "cc-veil cc-veil-on" : "cc-veil"} aria-hidden="true" />
    </CycledDisplayShell>
  );
}

/**
 * The only subscriber to cycle progress. A tick re-renders the shell chrome and
 * rail; the children are the caller's unchanged elements, so React skips them.
 */
function CycledDisplayShell(props: Omit<AmbientDisplayShellProps, "progress" | "beatProgress" | "held">) {
  const { progress, beatProgress, held } = useBoardProgress();
  return <AmbientDisplayShell {...props} progress={progress} beatProgress={beatProgress} held={held} />;
}

function ControlBar() {
  const board = useBoardController();
  const location = useLocation();
  const visible = board.controlsVisible || board.helpVisible;
  const current = board.rooms.findIndex((room) => location.pathname === `/${room.id}`);
  const [roomAnnouncement, setRoomAnnouncement] = useState("");
  const previousRoom = useRef<string | null>(null);
  useEffect(() => {
    const room = board.rooms[current];
    if (!room) return;
    if (previousRoom.current && previousRoom.current !== room.id) {
      setRoomAnnouncement(`${room.title}, room ${current + 1} of ${board.rooms.length}`);
    }
    previousRoom.current = room.id;
  }, [board.rooms, current]);
  return (
    <>
      {!visible ? <div className="cc-visually-hidden" data-testid="control-bar-controls" data-experience-surface="controls" data-experience-state="static" aria-hidden="true" /> : null}
      <nav className={visible ? "cc-controls cc-controls-visible" : "cc-controls"} aria-label="Board controls" data-testid={visible ? "control-bar-controls" : undefined} data-experience-surface={visible ? "controls" : undefined} data-experience-state={visible ? "ready" : undefined} aria-hidden={!visible}>
        <RclButton type="button" className="cc-control" onClick={() => board.dispatch("page-prev")} aria-label="Previous room">‹</RclButton>
        <RclButton type="button" className="cc-control" onClick={() => board.dispatch("pause-cycle")} aria-label={board.paused ? "Resume cycle" : "Pause cycle"}>{board.paused ? "▶" : "❚❚"}</RclButton>
        <RclButton type="button" className="cc-control" onClick={() => board.dispatch("page-next")} aria-label="Next room">›</RclButton>
        <span className="cc-room-dots" role="group" aria-label="Go to room">
          {board.rooms.map((room, i) => (
            <RclButton key={room.id} type="button" className={i === current ? "cc-room-dot cc-room-dot-current" : "cc-room-dot"} onClick={() => board.goTo(`/${room.id}`)} aria-label={room.title} aria-current={i === current ? "page" : undefined} children="" />
          ))}
        </span>
        <RclButton type="button" className="cc-control cc-control-text" onClick={() => board.goTo("/focus")}>Focus</RclButton>
        <RclButton type="button" className="cc-control cc-control-text" onClick={() => board.goTo("/open-loop")}>Open loop</RclButton>
        <RclButton type="button" className="cc-control cc-control-text" onClick={() => board.goTo("/settings")} aria-label="Settings">Settings</RclButton>
        <label className="cc-control cc-control-select">
          <span>Samples</span>
          <RclSelect options={[{ value: "mark", label: "mark" }, { value: "full", label: "full" }, { value: "hide", label: "hide" }]} value={board.samples} onValueChange={(selectedValue) => board.setSamples(selectedValue as SamplesMode)} aria-label="Sample visibility"></RclSelect>
        </label>
        <RclButton type="button" className="cc-control" onClick={() => board.dispatch("toggle-fullscreen")} aria-label="Toggle fullscreen">⛶</RclButton>
        <RclButton type="button" className="cc-control" onClick={() => board.dispatch("show-help")} aria-label="Help">?</RclButton>
        <output className="cc-ack" data-testid={visible ? "control-bar-acknowledgement" : undefined} data-experience-surface={visible ? "acknowledgement" : undefined} data-experience-state={visible ? "ready" : undefined} aria-live="polite">{board.acknowledgement}</output>
      </nav>
      {!visible ? <output className="cc-visually-hidden" data-testid="control-bar-acknowledgement" data-experience-surface="acknowledgement" data-experience-state="ready" aria-live="polite">{board.acknowledgement}</output> : null}
      <span className="cc-visually-hidden" data-testid="room-announcement" role="status" aria-live="polite">{roomAnnouncement}</span>
    </>
  );
}

function HelpOverlay() {
  const board = useBoardController();
  const rows: Array<[string, string, string, string]> = [
    ["Next / previous room", "← → · 1–9", "D-pad ◀ ▶", "swipe"],
    ["Next / previous section", "[ ]", "—", "cycle rail"],
    ["Pause / resume cycle", "space", "A", "long-press"],
    ["Fullscreen", "F", "menu (hold)", "control bar"],
    ["Show controls", "any key", "Y", "tap"],
    ["This help", "?", "view", "control bar"],
    ["Hide", "esc", "B", "tap away"],
  ];
  return (
    <div className="cc-help" role="dialog" aria-label="Board help" data-testid="shortcut-help" data-experience-surface="shortcut-help" data-experience-state="ready" onClick={() => board.dispatch("back")}>
      <div className="cc-help-panel" onClick={(event) => event.stopPropagation()}>
        <h2>Command Center</h2>
        <p>The board cycles rooms on its own. Any input pauses it; twenty seconds of quiet resumes it. Nothing here writes anywhere.</p>
        <Table mode="semantic">
          <thead><tr><th>Intent</th><th>Keyboard</th><th>Gamepad</th><th>Touch</th></tr></thead>
          <tbody>{rows.map((row) => <tr key={row[0]}>{row.map((cell, i) => <td key={i}>{cell}</td>)}</tr>)}</tbody>
        </Table>
        <p className="cc-help-inks">
          {(["solid", "dimmed", "hollow", "dotted"] as const).map((ink) => (
            <span key={ink} className="cc-legend-item"><InkSwatch ink={ink} />{INK_LABELS[ink]}</span>
          ))}
        </p>
        <p className="cc-help-url">?room=forge&amp;cycle=45&amp;samples=mark&amp;fullscreen=1 boots a configured kiosk.</p>
      </div>
    </div>
  );
}
