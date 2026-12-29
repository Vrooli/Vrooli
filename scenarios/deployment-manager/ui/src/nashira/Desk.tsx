const navy = "#131a54",
  blue = "#2436c9",
  yellow = "#ffc930",
  red = "#f2543d",
  mint = "#79e0b0";
export function Desk({
  kind,
  count = 0,
  active = true,
}: {
  kind: string;
  count?: number;
  active?: boolean;
}) {
  const robot = kind === "help",
    review = ["review", "done", "checks", "submission"].includes(kind);
  return (
    <svg
      viewBox="0 0 440 210"
      width="100%"
      aria-hidden="true"
      stroke={navy}
      strokeWidth="3.5"
      fill="white"
      strokeLinejoin="round"
      strokeLinecap="round"
    >
      <ellipse
        cx="219"
        cy="193"
        rx="188"
        ry="9"
        fill={navy}
        opacity=".14"
        stroke="none"
      />
      <path d="M22 191H420M38 198h33m286 0h22" fill="none" />
      <path d="M43 65h22m-11-11v22m320-36h14m-7-7v14" strokeWidth="4" />
      <g fill={navy}>
        <circle cx="74" cy="35" r="2" />
        <circle cx="403" cy="100" r="2" />
        <circle cx="34" cy="127" r="2" />
      </g>
      <g transform="translate(48 137)">
        <path
          d="M20 37Q-9-32 16-21L24 7Q29-39 42-32Q57-27 31 9Q68-20 57 3L30 37Z"
          fill={mint}
        />
        <path d="M6 19H49L43 53H13Z" fill={red} />
        <rect x="3" y="14" width="48" height="10" rx="3" />
      </g>
      {robot ? (
        <g>
          <path
            d="M166 145Q132 135 117 164L106 154M265 139Q310 160 321 125"
            stroke={navy}
            strokeWidth="16"
            fill="none"
          />
          <path d="M163 133h105l13 56H150Z" fill={blue} />
          <path d="M192 137h40v24h-40z" fill={yellow} />
          <g className={active ? "nod" : ""}>
            <path d="M213 47V21" />
            <circle cx="213" cy="17" r="10" fill={red} />
            <rect
              x="113"
              y="73"
              width="197"
              height="42"
              rx="10"
              fill={yellow}
            />
            <rect x="129" y="41" width="166" height="100" rx="32" />
            <rect x="143" y="57" width="139" height="67" rx="24" fill={navy} />
            <g fill={mint} stroke="none" className="blink">
              <rect x="171" y="77" width="12" height="24" rx="6" />
              <rect x="239" y="77" width="12" height="24" rx="6" />
            </g>
            <path d="M203 98q9 10 18 0" stroke="white" fill="none" />
          </g>
          <g transform="rotate(12 327 106)">
            <rect x="294" y="53" width="72" height="90" rx="6" fill="#fff4cc" />
            <rect x="313" y="46" width="34" height="16" rx="4" fill={red} />
            <path d="M307 81h31m-31 12h44m-44 12h25" />
            <path
              d="M327 120l7 6 15-16"
              stroke="#087451"
              fill="none"
              strokeWidth="5"
            />
          </g>
          <circle cx="311" cy="131" r="11" fill={yellow} />
          <path d="M111 188l-15-40h64l16 40Z" fill="#a8d6ff" />
          <path d="M160 188h54" strokeWidth="6" />
          <g transform="translate(338 163)">
            <path d="M30 4q32-4 8 16h-8" />
            <path d="M0 0h37v15q0 11-10 11H10Q0 26 0 15Z" fill={red} />
            <path className="steam" d="M14-7q10-8 0-16" fill="none" />
          </g>
        </g>
      ) : review ? (
        <g>
          <g transform="rotate(-7 210 105)">
            <rect x="132" y="23" width="160" height="162" rx="10" fill={blue} />
            <rect x="144" y="35" width="136" height="138" rx="4" />
            <path d="M175 49V23h22q12-24 28 0h23v26Z" fill={yellow} />
            {[0, 1, 2].map((i) => (
              <g
                key={i}
                transform={"translate(161 " + String(69 + i * 32) + ")"}
              >
                <rect
                  width="16"
                  height="16"
                  rx="4"
                  fill={i < count ? mint : yellow}
                />
                <path d="M26 4h54m-54 9h34" />
                {i < count ? (
                  <path d="M3 6l5 6L20-3" fill="none" />
                ) : (
                  <path d="M8 4v4m0 4v.2" strokeWidth="2.5" />
                )}
              </g>
            ))}
          </g>
          <g className={active ? "nod" : ""}>
            <path d="M297 130l52 43" strokeWidth="23" />
            <path d="M297 130l52 43" stroke={red} strokeWidth="15" />
            <circle cx="274" cy="109" r="46" fill={yellow} />
            <circle cx="274" cy="109" r="37" fill="#d7f4ff" />
            <path
              d="M248 102q4-15 20-18"
              fill="none"
              stroke="white"
              strokeWidth="7"
            />
            {count >= 3 ? (
              <path
                d="M257 110l12 12 23-26"
                strokeWidth="8"
                stroke="#087451"
                fill="none"
              />
            ) : (
              <path d="M274 94v19m0 12v.2" strokeWidth="8" />
            )}
          </g>
        </g>
      ) : (
        <g>
          <path d="M174 152h62l5 28 19 8H149l21-8Z" fill="#a3b5ef" />
          <rect x="86" y="22" width="238" height="139" rx="12" fill={navy} />
          <rect x="95" y="31" width="220" height="115" rx="5" fill="#b5dcff" />
          <path
            d="M100 76h50q-3-11-14-10-6-23-24-4-11 0-12 14m150-24h58q-4-8-15-9-13-21-27 0-13 0-16 9"
            stroke="none"
          />
          <circle cx="222" cy="58" r="16" fill={yellow} stroke="none" />
          <path d="M95 109h220v35H95" fill={mint} stroke="none" />
          <path d="M153 144V79h104v65" fill="#fff6d1" />
          <path d="M165 144v-38h26v38m15-39h39v24h-39z" fill={blue} />
          <path
            d="M144 84l14-26h94l14 26v5q-12 16-24 0-12 16-24 0-12 16-24 0-12 16-25 0-12 16-25 0Z"
            fill={red}
          />
          <path
            d="M169 84l9-26h18l-2 26v5q-12 16-25 0Zm49 0-3-26h18l9 26v5q-12 16-24 0Z"
            strokeWidth="2"
          />
          <rect x="271" y="72" width="66" height="118" rx="12" fill={blue} />
          <rect x="277" y="80" width="54" height="101" rx="7" fill="#ffefbb" />
          <path d="M297 86h14" />
          <g className="nod">
            <path d="M304 102l23 11v27l-23 12-23-12v-27Z" fill={yellow} />
            <path
              d="M281 113l23 11 23-11m-23 11v28m-11-45 22 11v11"
              fill="none"
            />
          </g>
          {Array.from({ length: 5 }, (_, i) => (
            <circle
              key={i}
              cx={142 + 31 * i}
              cy="153"
              r="4"
              stroke="none"
              fill={i < count ? mint : "#585e86"}
            />
          ))}
          <path
            d="M347 88h22q14 0 14 14v22"
            strokeDasharray="4 8"
            fill="none"
            className="sendline"
          />
          <path d="M374 120l9 10 9-10" fill="none" />
          <circle cx="382" cy="166" r="21" fill={mint} />
          <path d="M370 166l9 8 13-17" fill="none" strokeWidth="5" />
        </g>
      )}
    </svg>
  );
}
