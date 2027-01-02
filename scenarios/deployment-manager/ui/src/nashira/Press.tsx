const ink = "#131a54",
  blue = "#293fdd",
  coral = "#ff5945",
  mint = "#8df6ae";

function Porter({ inspect, active }: { inspect?: boolean; active: boolean }) {
  const cap = inspect ? coral : blue;
  return (
    <g
      transform={inspect ? "translate(472 64) scale(-1 1)" : "translate(8 64)"}
    >
      <path d="M21 77v33h12m6-33 5 33h10" strokeWidth="7" />
      <path d="M16 81V54q0-17 15-17t15 17v27Z" fill={cap} />
      <path d="M23 41v21h16V42m-23 24h30v15H16z" fill="white" />
      <g className={active && !inspect ? "pr-nod" : ""}>
        <path fill={ink} d="M15 19q-7 23 12 23l14-12V17Z" />
        <path
          fill={inspect ? "#b76b46" : "#ffb69c"}
          d="M24 16h24v8l5 5-5 2v3q0 12-18 8l-4-6q-11 0-8-8 1-4 6-2Z"
        />
        <path d="M41 24v2m-1 10q3 2 7 0" strokeWidth="2.5" />
        <path fill={cap} d="M12 17Q12 0 30 0q16 0 18 16l9 1v4H12Z" />
        <path d="M13 16h35" strokeWidth="2.5" />
        <path d="M31 6v5" stroke="white" strokeWidth="4" />
      </g>
      {inspect ? (
        <g className={active ? "pr-look" : ""}>
          <path d="M34 60 57 64 72 46" strokeWidth="10" />
          <path d="M34 60 57 64 72 46" stroke={cap} strokeWidth="5" />
          <path d="M69 53 85 31" strokeWidth="7" />
          <circle
            cx="91"
            cy="21"
            r="17"
            fill="#cef6ff"
            fillOpacity=".65"
            strokeWidth="5"
          />
          <path d="M81 20q1-7 8-9" stroke="white" />
          <circle cx="72" cy="47" r="6" fill="white" />
        </g>
      ) : (
        <g>
          <path d="m37 73 6-29 16 4 14-5-6 29-15 6Z" fill="#fff" />
          <path
            d="M58 51 53 73m-6-21 6 2m-7 3 6 2m9 5 4-9"
            stroke={blue}
            strokeWidth="2"
          />
          <path d="M21 54q-5 16 18 11" strokeWidth="11" />
          <path d="M21 54q-5 16 18 11" stroke={cap} strokeWidth="5" />
          <circle cx="39" cy="65" r="6" fill="white" />
        </g>
      )}
    </g>
  );
}

function Box({ x, open, done }: { x: number; open?: boolean; done?: boolean }) {
  return (
    <g transform={`translate(${x} 85)`}>
      <path d="M0 0h63v41H0z" fill="#ffb479" />
      <path d="M47 0h16v41H47z" fill="#ed764c" />
      {open ? (
        <>
          <path d="M0 0h47l-9-12H-9ZM47 0h16l8-12H55Z" fill="#ffdbab" />
          <path d="M5 7h34" stroke="#ffdbab" />
        </>
      ) : (
        <path d="M16 0v16l7-4 7 4V0Z" fill="white" strokeWidth="2.5" />
      )}
      <path
        d="M8 34h14m-11-5v-8l-3 3m3-3 3 3m5 5v-8l-3 3m3-3 3 3"
        strokeWidth="2.5"
      />
      {done && (
        <g className="pr-done">
          <circle cx="45" cy="19" r="19" fill={mint} />
          <path d="m36 19 6 6 12-13" strokeWidth="5" />
        </g>
      )}
    </g>
  );
}

export function Press({ step }: { step: number }) {
  return (
    <svg
      viewBox="0 0 480 190"
      aria-hidden="true"
      className="parcel-press"
      style={{ display: "block", width: "100%", height: "auto" }}
      fill="none"
      stroke={ink}
      strokeWidth="3.5"
      strokeLinecap="round"
      strokeLinejoin="round"
    >
      <style>{`
      @keyframes pressWheel {to {transform:rotate(1turn)}}
      @keyframes pressPack {40%,65% {transform:translateY(21px)}}
      @keyframes pressDrop {0%,12% {transform:translateY(-9px) rotate(-7deg)} 62%,88% {transform:translateY(37px)}}
      @keyframes pressNod {50% {transform:rotate(10deg)}}
      @keyframes pressLook {50% {transform:rotate(13deg)}}
      @keyframes pressPop {0% {transform:scale(.4)} 65% {transform:scale(1.15)}}
      @keyframes pressFlash {50% {opacity:.25}}
      .parcel-press .pr-wheel,.parcel-press .pr-done,.parcel-press .pr-drop,.parcel-press .pr-nod {transform-box:fill-box;transform-origin:center}
      .parcel-press .pr-wheel {animation:pressWheel 2s linear infinite}
      .parcel-press .pr-nod {animation:pressNod 1.8s ease-in-out infinite}
      .parcel-press .pr-drop {animation:pressDrop 1.8s ease-in-out infinite}
      .parcel-press .pr-pack {animation:pressPack 1.3s ease-in-out infinite}
      .parcel-press .pr-look {transform-origin:34px 60px;animation:pressLook 1.5s ease-in-out infinite}
      .parcel-press .pr-done {animation:pressPop .48s ease-out}
      .parcel-press .pr-flash {animation:pressFlash 1.6s ease-in-out infinite}
      @media(prefers-reduced-motion:reduce){.parcel-press *{animation:none!important}}
    `}</style>
      <ellipse
        cx="240"
        cy="178"
        rx="219"
        ry="7"
        stroke="none"
        fill={ink}
        opacity=".12"
      />
      <path d="M12 177H468M81 36v14m-7-7h14m300-23v14m-7-7h14m-67 18h9m-4-5v10" />
      <path d="M189 129V46q0-15 15-15h73q15 0 15 15v83" strokeWidth="17" />
      <path
        d="M189 129V46q0-15 15-15h73q15 0 15 15v83"
        stroke="#8898f2"
        strokeWidth="10"
      />
      <g className={step === 2 ? "pr-pack" : ""}>
        <path d="M228 18h25v36h-25z" fill="white" />
        <rect x="205" y="51" width="71" height="12" rx="3" fill={coral} />
      </g>
      <rect x="176" y="15" width="129" height="31" rx="8" fill={blue} />
      <circle cx="240" cy="26" r="21" fill="white" />
      <path d="M227 26a13 13 0 0 1 26 0" stroke="#96a3ee" strokeWidth="5" />
      <path
        d="M240 26v-12"
        transform={`rotate(${step * 34 - 68} 240 26)`}
        stroke={coral}
        strokeWidth="4"
      />
      <circle cx="240" cy="26" r="2" fill={ink} />
      <path d="M190 26h16m-16 8h16" stroke="white" strokeWidth="3" />
      <circle cx="283" cy="30" r="7" fill={step === 4 ? mint : "#ffca33"} />
      <g className={step === 1 ? "pr-drop" : ""}>
        <rect x="114" y="29" width="36" height="34" rx="6" fill="white" />
        <path d="M115 39h34M126 46l-5 5 5 5m12-10 5 5-5 5" strokeWidth="2.5" />
        <path d="M120 34h1m5 0h1" strokeWidth="2" />
      </g>
      <Box x={105} open />
      <Box x={209} />
      <Box x={315} done={step === 4} />
      {step === 4 && (
        <path className="pr-flash" d="M343 68l-6-10m21 6V48m14 20 7-11" />
      )}
      <path d="M104 143v33h15l7-33m248 0v33h-15l-7-33" fill={blue} />
      <rect x="79" y="126" width="322" height="30" rx="15" fill={ink} />
      {Array.from({ length: 13 }, (_, i) => (
        <g key={i} transform={`translate(${96 + i * 24} 141)`}>
          <circle r="11" fill="#fff" strokeWidth="2" />
          <path
            style={{ animationDelay: `-${i * 0.14}s` }}
            className={step < 4 ? "pr-wheel" : ""}
            d="M-5 0H5"
            stroke="#6979cd"
            strokeWidth="4"
          />
        </g>
      ))}
      <Porter active={step === 0} />
      <Porter inspect active={step === 3} />
    </svg>
  );
}
