const ink = "#131A54",
  gold = "#FFC930",
  red = "#F2543D",
  blue = "#2E45E6",
  leaf = "#A6D08B",
  teal = "#0F8A86",
  cream = "#FFF0D2",
  pink = "#FF9DB6";
const motion = `
@media (prefers-reduced-motion:no-preference){
.nash-front .breeze{animation:nash-cloud 12s ease-in-out infinite alternate}
.nash-front .flash{animation:nash-flash 4s ease-in-out infinite;transform-box:fill-box;transform-origin:center}
.nash-front .pass{animation:nash-cross 19s linear infinite}
.nash-front .step{animation:nash-step .37s ease-in-out infinite alternate;transform-origin:0px -17px}
.nash-front .lift{animation:nash-lift 4s ease-in-out infinite alternate}
.nash-front .rays{animation:nash-spin 50s linear infinite;transform-origin:64px 44px}
}
@keyframes nash-cloud{to{transform:translateX(-32px)}}
@keyframes nash-flash{0%,30%,55%,100%{transform:scale(.45)}42%{transform:scale(1.15) rotate(90deg)}}
@keyframes nash-cross{from{transform:translateX(-30px)}to{transform:translateX(470px)}}
@keyframes nash-step{from{transform:rotate(-27deg)}to{transform:rotate(27deg)}}
@keyframes nash-lift{to{transform:translateY(-10px)}}
@keyframes nash-spin{to{transform:rotate(360deg)}}
`;
function Walker({ reverse = false, work = false }) {
  return (
    <g
      transform={
        reverse ? "translate(440 195) scale(-.89 .89)" : "translate(0 201)"
      }
    >
      <g
        className="pass"
        transform={reverse ? "translate(126)" : "translate(148)"}
        style={{
          animationDelay: reverse ? "-6.9s" : "-6.7s",
          animationDuration: reverse ? "23s" : "19s",
        }}
      >
        <ellipse cy="1" rx="15" ry="3" fill={ink} opacity=".13" stroke="none" />
        {[1, -1].map((i) => (
          <path
            key={i}
            className="step"
            style={{
              animationDirection: i === 1 ? "alternate" : "alternate-reverse",
            }}
            d={`M${2 * i} -17v16h4`}
          />
        ))}
        <g strokeWidth="2">
          <path
            d="M-6-31q6-7 12 0l3 16H-9Z"
            fill={work ? gold : reverse ? teal : pink}
          />
          <circle cy="-39" r="6.5" fill={reverse ? "#ffd9bb" : "#bf7854"} />
          <path d="M-7-38q-2-10 7-9 6 0 7 6l-7-1q-2 5-7 4" fill={ink} />
          {work ? (
            <path d="M-8-40q1-10 9-9 6 1 6 7l4 2Z" fill={gold} />
          ) : (
            !reverse && <circle cx="-6" cy="-46" r="4" fill={ink} />
          )}
          <path d="M0-28l3 7 6 1" />
          {!work && (
            <>
              <path d="M6-16q3-9 6 0" />
              <path d="M4-16h10l1 11H3Z" fill={reverse ? red : gold} />
            </>
          )}
        </g>
      </g>
    </g>
  );
}
function Tree({ x, size }: { x: number; size: number }) {
  return (
    <g transform={`translate(${x} 181) scale(${size})`}>
      <path
        d="M0-29c-38 0-30-32-23-39-3-26 8-44 23-44 19 0 26 24 23 43 12 16 9 40-23 40Z"
        fill={leaf}
      />
      <path
        d="M-21-43Q17-38 17-91Q22-82 21-68Q43-20-21-43"
        fill={teal}
        stroke="none"
      />
      <path d="M0 0v-70m0 25-12-12m12 4 9-9" />
      <path d="M-14-82q1-11 8-16" stroke="white" />
    </g>
  );
}
export function Facade({ kind }: { kind: "live" | "staging" | "store" }) {
  const work = kind === "staging",
    store = kind === "store",
    accent = store ? blue : work ? gold : red;
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 440 210"
      className="nash-front"
      style={{
        display: "block",
        width: "100%",
        height: "auto",
        overflow: "hidden",
      }}
      fill="none"
      stroke={ink}
      strokeWidth="3.5"
      strokeLinejoin="round"
      strokeLinecap="round"
    >
      <style>{motion}</style>
      <g className="rays">
        {Array.from({ length: 12 }, (_, i) => (
          <path key={i} d="M64 12v6" transform={`rotate(${30 * i} 64 44)`} />
        ))}
      </g>
      <circle cx="64" cy="44" r="18" fill={gold} />
      <g className="breeze" fill="white" strokeWidth="2.7">
        <path d="M344 51c-19 0-16-24 1-22 5-26 39-25 44-2 11-6 21 0 22 8 16-3 19 16 5 16Z" />
        <path d="M119 40c-11 0-10-15 2-14 4-17 26-16 28 1 15-4 18 13 6 13Z" />
      </g>
      <path
        stroke="none"
        fill="#85b9f1"
        d="M0 178V102h18V87h24v37h39V94h16V71h44v106h156V92h28V74h32v34h42V85h31v23h10v70Z"
      />
      <path d="M-4 180h448v35H-4Z" fill={cream} />
      <path d="M-4 204h448v10H-4Z" fill="#ada6c0" strokeWidth="3" />
      <path
        d="M22 180l-11 23m125-23-6 23m168-23 6 23m107-23 11 23"
        strokeWidth="2"
        opacity=".25"
      />
      <Tree x={51} size={0.84} />
      <Tree x={391} size={1.05} />
      <path
        d="M-4 180v-17q8-14 20-6 6-26 31-8 16-10 24 11 18-4 20 20Zm444 0v-33q-21-6-26 10-21-9-23 8-25-8-27 15Z"
        fill={teal}
      />
      {work && (
        <g strokeWidth="3">
          <path d="M332 179V9h19v170Z" fill={gold} />
          <path d="M332 28l19 19-19 19 19 19-19 19 19 19-19 19 19 19-19 18" />
          <path d="M207 10h162v13H207Z" fill={gold} />
          <path d="M210 22l13-12 14 12 14-12 14 12 14-12 14 12 14-12 14 12 14-12 14 12 14-12" />
        </g>
      )}
      <path d="M121 63h207v117H121Z" fill={ink} />
      <rect
        x="116"
        y="54"
        width="207"
        height="126"
        rx="7"
        fill={store ? pink : cream}
      />
      <path d="M117 79h205M117 167h205" />
      {[red, gold, leaf].map((c, i) => (
        <circle
          key={c}
          cx={131 + i * 15}
          cy="67"
          r="4"
          strokeWidth="2"
          fill={c}
        />
      ))}
      <rect
        x="260"
        y="63"
        width="49"
        height="8"
        rx="4"
        strokeWidth="2.5"
        fill="white"
      />
      <path d="M132 102h111v53H132Z" fill={blue} />
      <path
        d="M137 152l33-46h15l-33 46Zm23 0 33-46h6l-33 46Z"
        fill="white"
        opacity=".28"
        stroke="none"
      />
      <path d="M127 155h121v8H127Z" fill="white" />
      <path d="M257 105h49v75h-49Z" fill={accent} />
      <path d="M265 113h33v40h-33Z" fill="#a8d6ff" />
      <path d="M270 136l10-13m-5 20 14-18" stroke="white" />
      <circle cx="268" cy="165" r="3" fill={ink} stroke="none" />
      {store ? (
        <g strokeWidth="2.5">
          {[148, 181, 198].map((x, i) => (
            <g key={x} transform={`translate(${x} ${i === 1 ? 114 : 134})`}>
              <rect width="27" height="20" fill={i === 1 ? cream : gold} />
              <path d="M13 1v7" />
            </g>
          ))}
        </g>
      ) : (
        <g>
          <path
            d="M190 116l30 13-12 5 8 13-9 5-8-14-8 10Z"
            fill="white"
            strokeWidth="3"
          />
          <path className="flash" d="M178 116v12m-6-6h12" stroke="white" />
        </g>
      )}
      <g strokeWidth="3">
        {Array.from({ length: 9 }, (_, i) => (
          <path
            key={i}
            d={`M${116 + 23 * i} 79h23L${107 + 25 * (i + 1)} 99v3a12.5 10 0 0 1-25 0v-3Z`}
            fill={i % 2 ? (work ? ink : "white") : accent}
          />
        ))}
        <path d="M107 99h225" strokeWidth="2.5" />
      </g>
      {work ? (
        <g className="lift" strokeWidth="3">
          <path d="M220 22v16m-14 8 14-9 14 9" />
          <rect x="192" y="45" width="56" height="27" fill={gold} rx="5" />
          <path d="M204 59h32" strokeDasharray="1 14" strokeWidth="6" />
        </g>
      ) : (
        <g>
          <circle cx="222" cy="43" r="31" fill={ink} />
          <circle cx="219" cy="39" r="30" fill="white" />
          {store ? (
            <>
              <path d="M204 33h30l2 22h-34Z" fill={gold} />
              <path d="M212 36v-6a7 7 0 0 1 14 0v6" />
            </>
          ) : (
            <g strokeWidth="3">
              <circle cx="219" cy="39" r="22" fill={leaf} />
              <ellipse cx="219" cy="39" rx="10" ry="22" />
              <path d="M199 31h40m-40 16h40" />
            </g>
          )}
          <path d="M172 44h6m-1-14 6 4m76 0 6-4m-6 14h7" />
        </g>
      )}
      {work ? (
        <g strokeWidth="3">
          <path d="M232 186l7-30h7l7 30m46 0 7-30h7l7 30" fill={gold} />
          <path d="M229 149h94v17h-94Z" fill="white" />
          {[233, 253, 273, 293, 313].map((x) => (
            <path
              key={x}
              d={`M${x} 162l6-9`}
              stroke={red}
              strokeLinecap="butt"
              strokeWidth="8"
            />
          ))}
          <path d="M84 185l11-32h5l11 32Z" fill={red} />
          <path d="M92 171h12" stroke="white" strokeWidth="5" />
          <path d="M81 185h33" />
        </g>
      ) : (
        <g>
          <path
            d="M344 178q-30-22-8-24-10-25 9-24 5-18 17-9 9 4 0 19 16 2 6 15 10 10-10 23Z"
            fill={leaf}
          />
          <path d="M351 170v-30m0 21-10-11m10 5 9-9" />
          <path d="M334 164h35l-4 21h-27Z" fill={red} />
        </g>
      )}
      <Walker work={work} />
      {!work && <Walker reverse />}
    </svg>
  );
}
