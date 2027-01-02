import type { Destination } from "./destinations";

// The cable, package and cloud move with their destinations.
export function DeliveryArt({ target }: { target: Destination }) {
  return (
    <svg
      aria-hidden="true"
      viewBox="0 0 200 132"
      className="delivery-art"
      fill="none"
    >
      <path
        d="M17 116h166"
        stroke="#131A54"
        strokeWidth="4"
        strokeLinecap="round"
      />
      <path fill="#131a54" opacity=".12" d="M39 122h122l13 5H26z" />
      <path
        d="M27 44v14m-7-7h14m132-26v16m-8-8h16"
        stroke="#131a54"
        strokeWidth="3"
        strokeLinecap="round"
      />
      {target === "cloud" && (
        <>
          <path
            d="M103 78V39m-9 32V51m18 14V46"
            stroke="#131a54"
            strokeWidth="3"
            strokeDasharray="4 5"
            className="pulse-wire"
          />
          <g className="fly-parcel">
            <path
              d="M66 59c-25-1-24-36 1-36 10-29 52-24 55 2 27-9 42 34 9 34z"
              fill="#131a54"
            />
            <path
              d="M62 53c-22-2-18-31 3-30 9-26 49-24 52 2 23-11 39 28 10 28z"
              fill="white"
              stroke="#131a54"
              strokeWidth="4"
            />
            <path
              d="M96 44V23m-9 9 9-9 9 9"
              stroke="#2436c9"
              strokeWidth="5"
              strokeLinecap="round"
              strokeLinejoin="round"
            />
          </g>
          {[68, 92].map((y) => (
            <g key={y}>
              <rect
                x="50"
                y={y}
                width="108"
                height="24"
                rx="5"
                fill="#131a54"
              />
              <rect
                x="44"
                y={y}
                width="96"
                height="24"
                rx="5"
                stroke="#131a54"
                strokeWidth="4"
                fill="#2436c9"
              />
              <circle cx="56" cy={y + 12} r="4" fill="#8df6ae" />
              <path stroke="white" strokeWidth="4" d={`M98 ${y + 12}h30`} />
            </g>
          ))}
        </>
      )}
      {target === "desktop" && (
        <>
          <path
            d="M79 84h20v29H79zM61 111h55v4H61z"
            fill="white"
            stroke="#131a54"
            strokeWidth="4"
          />
          <rect x="34" y="14" width="126" height="80" rx="8" fill="#131a54" />
          <rect
            x="31"
            y="11"
            width="122"
            height="80"
            rx="8"
            fill="#fff"
            stroke="#131a54"
            strokeWidth="4"
          />
          <path d="M39 19h106v57H39z" fill="#2436c9" />
          <path
            d="M39 19h45L44 76h-5zm65 0h7L72 76h-7z"
            fill="#fff"
            opacity=".16"
          />
          <circle cx="92" cy="83" r="3" fill="#131a54" />
          <g className="drop-parcel">
            <path
              d="M92 31v24m-11-9 11 11 11-11M78 65h28"
              stroke="white"
              strokeWidth="5"
              strokeLinecap="round"
              strokeLinejoin="round"
            />
          </g>
          <g stroke="#131a54" strokeWidth="3.5" strokeLinejoin="round">
            <path fill="#ff7456" d="m118 70 26-10 27 10v36l-27 10-26-10z" />
            <path fill="#fff" d="m118 70 26-10 27 10-27 10z" />
            <path fill="#ed4334" d="m144 80 27-10v36l-27 10z" />
            <path d="m132 65 25 10v11" strokeWidth="6" />
          </g>
        </>
      )}
      {target === "plugin" && (
        <>
          <path
            d="M15 84q27 1 27-18m101-1q31 0 31 26t-26 25H76"
            stroke="#131a54"
            strokeWidth="7"
          />
          <g stroke="#131a54" strokeWidth="4" strokeLinejoin="round">
            <g className="fit-plug">
              <path d="M76 49h24v9H76zm0 22h24v9H76z" fill="#fff" />
              <path d="M76 38v53H61a26.5 26.5 0 1 1 0-53z" fill="#ed523c" />
              <path fill="#fff" d="M65 34h12v61H65z" />
            </g>
            <rect
              x="100"
              y="33"
              rx="13"
              width="61"
              height="66"
              fill="#131a54"
            />
            <rect x="96" y="29" rx="13" width="61" height="66" fill="#fff" />
            <path d="M126 28V14" />
            <circle cx="126" cy="11" r="6" fill="#ed523c" />
            <rect x="104" y="43" width="45" height="27" rx="9" fill="#2436c9" />
            <path
              d="M117 53v7m18-7v7"
              stroke="#fff"
              strokeWidth="6"
              strokeLinecap="round"
            />
            <path d="M116 78q10 12 21 0" />
          </g>
        </>
      )}
    </svg>
  );
}
