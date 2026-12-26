import { useId } from "react";
import { ArrowLeft, ChevronRight, CornerDownLeft, EllipsisVertical, Monitor, Puzzle, RotateCw, Star } from "lucide-react";
import "./chrome-art.css";

type Scene = "save" | "address" | "developer" | "load" | "ready" | "share" | "agent-tabs" | "desktop";

function Cove() {
  return (
    <g fill="#eec491">
      <path d="M68 70h304v79H68z" />
      <circle cx="230" cy="94" r="17" fill="#fff2c8" />
      <path d="M67 119 144 86l9 2 22 10 19 3 12 6 9 1 7 4 29-4 22-9 9-1 18-11 17-5 15-9 40 9v67H68z" fill="#b89b75" />
      <path d="M67 110 122 96l12 2 12-3 27 12 17 4 10 7 14 1 30-2 28-10 11-1 18-8 13-3 27-14 31-4v72H68z" fill="#688f78" />
      <path d="M68 118h304v32H68z" fill="#85b6a0" />
      <path d="M186 118h88l-38 3 12 1-56 5 28-5-18-1Z" fill="#ffdc9e" />
      <path d="M68 90q30 2 50 18l17 2 10 4 17 4 9 5-29 4 26 1 16 6 19 1 22 15H68zM372 91l-29 3-15 9-14 1-8 5-17 3-25 11 22 2-13 3-20 2-17 7 30 1 20 12h86z" fill="#2b625c" />
      <path d="m68 103 35 7 14 14 28 2 8 5 21 7 7 11H68zM372 102l-22 5-8 8-12 2-19 12-20 1-23 9-16 11h120z" fill="#123e3d" />
      <path d="m188 84 4 2 4-3m2 7 3 2 4-3m-22 3 2 1 2-1" stroke="#3a5047" fill="none" strokeWidth="1.2" />
    </g>
  );
}

function Folder() {
  return (
    <g className="vc-drawing-shadow" transform="translate(151 26)">
      <path fill="#c87b37" d="M0 16Q0 7 9 7h35q4 0 9 6l5 5h61q9 0 9 9v64q0 8-9 8H9q-9 0-9-8Z" />
      <g className="vc-drawing-document">
        <rect x="16" y="-4" width="96" height="81" rx="8" fill="#fffff9" stroke="#dfddca" />
        <Puzzle x="44" y="6" width="40" height="40" fill="#1a7061" stroke="#1a7061" />
      </g>
      <path fill="#f6bd62" stroke="#ffe4a0" d="M-7 50q-1-6 7-6h126q10 0 8 8l-7 40q-1 7-9 7H10q-9 0-10-7Z" />
      <path fill="none" stroke="#ffebbc" strokeWidth="3" d="M9 54h38m-36 8h21" />
    </g>
  );
}

function Pointer({ x, y, motion }: { x: number; y: number; motion: string }) {
  return (
    <g transform={`translate(${x} ${y})`}>
      <g className={`vc-drawing-pointer vc-drawing-${motion}`}>
        <circle className="vc-drawing-ring" r="10" fill="none" stroke="#098270" strokeWidth="2" />
        <path d="M0 0 2 22l6-6 5 10 5-3-5-10 9-1Z" fill="#122e2b" stroke="white" strokeWidth="1.8" />
      </g>
    </g>
  );
}

// Keep the controls in their physical positions in Chrome, including when
// the surrounding guide reads right-to-left.
export function ChromeArt({ scene, developer, unpacked }: { scene: Scene; developer?: string; unpacked?: string }) {
  const id = useId();
  const windowId = id + "-browser";
  const load = scene === "load" || scene === "developer";
  const share = scene === "share";
  const longLabel = (unpacked?.length ?? 0) > 18;
  return (
    <svg className="vc-drawing" aria-hidden="true" viewBox="0 0 440 154" fill="none" strokeLinecap="round" strokeLinejoin="round" direction="ltr">
      <defs>
        <clipPath id={windowId}>
          <rect x="69" y="17" width="302" height="122" rx="11" />
        </clipPath>
      </defs>
      <circle cx="349" cy="88" r="63" fill="#f5d697" />
      <path fill="#c7dbbb" d="M0 58q63 11 147 62l56 22 78-38c44-15 81-17 159-66v116H0Z" />
      <path fill="#8eb7a2" d="M0 91c59-22 133 53 204 43 91 0 140-19 236-65v85H0Z" />
      <path fill="#4b8b78" d="M0 114q39-6 114 25l151 1c81-22 113 1 175-34v48H0Z" />
      <path d="M31 40q8 0 11 6 1-7 8-9M45 57q5 0 7 4 1-5 6-6M385 23q5 0 7 4 1-5 6-6" stroke="#477b69" strokeWidth="1.6" />
      {scene === "save" ? <Folder /> : <>
        <g className="vc-drawing-shadow">
          <rect x="69" y="17" width="302" height="122" rx="11" fill="#fffffc" />
          <g clipPath={`url(#${windowId})`}>
            <path d="M69 17h302v25H69z" fill="#c6dbd5" />
            <circle cx="84" cy="30" r="3" fill="#e17d59" />
            <circle cx="94" cy="30" r="3" fill="#e7b148" />
            <circle cx="104" cy="30" r="3" fill="#438377" />
            <path d="M113 42q4 0 4-7v-5q0-8 8-8h73q8 0 8 8v5q0 7 4 7Z" fill="#fffffc" />
            <circle cx="130" cy="32" r="4" fill="#157668" />
            <path d="M141 32h34m48 0h36m25 0h27" stroke="#829f98" strokeWidth="4" />
            <path d="m193 30 4 4m-4 0 4-4m72-7v11m55-5h8m-4-4v8" stroke="#54756f" />
            <g stroke="#496960">
              <ArrowLeft x="79" y="50" width="12" height="12" />
              <RotateCw x="98" y="50" width="12" height="12" />
              <rect x="118" y="47" width="184" height="18" rx="9" fill="#eef3ef" stroke="none" />
              <Star x="284" y="51" width="10" height="10" />
              <Puzzle x="312" y="49" width="14" height="14" />
              <circle cx="340" cy="56" r="6" fill="#eba875" stroke="none" />
              <EllipsisVertical x="349" y="50" width="12" height="12" />
            </g>
            {load ? <>
              <path d="M70 70h300v69H70z" fill="#f3f6f4" />
              <text x="318" y="89" textAnchor="end">{developer}</text>
              <rect x="325" y="77" width="30" height="15" rx="7.5" fill="#1b7167" />
              <circle cx="347" cy="84.5" r="5.5" fill="white" className="vc-drawing-switch" />
              <rect className="vc-drawing-load" x="84" y="101" width={longLabel ? 270 : 151} height="28" rx="14" fill="#fff" stroke="#29756a" />
              <text x={longLabel ? 219 : 159.5} y="119" textAnchor="middle" textLength={longLabel ? 239 : undefined} lengthAdjust="spacingAndGlyphs">{unpacked}</text>
            </> : <Cove />}
          </g>
          <rect x="69" y="17" width="302" height="122" rx="11" stroke="#193f38" strokeWidth="2.3" />
        </g>
        {scene === "address" && <g className="vc-drawing-shadow">
          <rect x="86" y="40" width="268" height="43" rx="21.5" fill="#fffffc" stroke="#196c5f" strokeWidth="2" />
          <text x="104" y="67" className="vc-drawing-address">chrome://extensions</text>
          <path d="M304 52v19" stroke="#166759" strokeWidth="1.5" className="vc-drawing-caret" />
          <CornerDownLeft stroke="#166759" x="317" y="52" width="19" height="19" />
        </g>}
        {scene === "developer" && <Pointer x={339} y={86} motion="to-switch" />}
        {scene === "load" && <Pointer x={203} y={118} motion="to-load" />}
        {share && <>
          <circle cx="319" cy="56" r="15" stroke="#226b5d" fill="#ffe5a7" strokeWidth="1.8" />
          <Puzzle x="310" y="47" width="18" height="18" stroke="#163f38" />
          <g className="vc-drawing-menu vc-drawing-shadow">
            <rect x="148" y="75" width="234" height="45" rx="10" fill="#fffffc" stroke="#adc2b7" />
            <rect x="155" y="81" width="220" height="33" rx="6" fill="#e4f0e8" />
            <Monitor x="166" y="89" width="17" height="17" stroke="#116254" />
            <text x="191" y="102">Vrooli Device Control</text>
            <ChevronRight x="353" y="90" width="15" height="15" stroke="#116254" />
          </g>
          <Pointer x={305} y={104} motion="to-share" />
        </>}
        {scene === "agent-tabs" && <>
          <circle cx="319" cy="56" r="15" stroke="#226b5d" fill="#ffe5a7" strokeWidth="1.8" />
          <Puzzle x="310" y="47" width="18" height="18" stroke="#163f38" />
          <g className="vc-drawing-menu vc-drawing-shadow">
            <rect x="147" y="73" width="236" height="58" rx="10" fill="#fffffc" stroke="#adc2b7" />
            <rect x="154" y="79" width="222" height="45" rx="6" fill="#e4f0e8" />
            <Monitor x="165" y="85" width="16" height="16" stroke="#116254" />
            <rect x="190" y="88" width="98" height="6" rx="3" fill="#89afa2" />
            <rect x="190" y="100" width="61" height="5" rx="2.5" fill="#b3c9bf" />
            <rect x="332" y="93" width="32" height="17" rx="8.5" fill="#1b7167" />
            <circle cx="355" cy="101.5" r="6" fill="white" className="vc-drawing-switch" />
          </g>
          <Pointer x={315} y={103} motion="to-share" />
        </>}
        {scene === "ready" && <>
          <g className="vc-drawing-tab vc-drawing-shadow">
            <rect x="111" y="10" width="129" height="35" rx="10" fill="#126253" stroke="#fffdf6" strokeWidth="2.5" />
            <circle cx="129" cy="27" r="9" fill="#c4e8d6" />
            <path stroke="#116254" strokeWidth="2" d="m125 27 3 3 5-6" />
            <path stroke="#e0f3e8" strokeWidth="5" d="M149 27h50" />
            <path stroke="white" strokeWidth="1.6" d="m219 24 6 6m-6 0 6-6" />
          </g>
          <Pointer x={188} y={35} motion="to-tab" />
        </>}
      </>}
      <g fill="#205f50">
        <path d="M0 115q27 0 38 25-5-11-1-29 16 11 19 34 6-15 26-19-4 17-20 23l63 5H0zM440 124q-20-2-39 17 8-18 3-40-17 12-19 41-3-9-19-15 0 14 11 19l-44 8h107z" />
      </g>
    </svg>
  );
}
