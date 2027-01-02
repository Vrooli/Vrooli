import { Check, Net } from "./shared";

function ComposeFlight({ platform }) {
  return (
    <div className="cf-sky" aria-hidden="true">
      <svg viewBox="0 0 360 360" preserveAspectRatio="xMidYMid slice">
        <defs>
          <linearGradient id="cfAir" x2=".16" y2="1">
            <stop stopColor="#9fcdff" />
            <stop offset=".55" stopColor="#e4f2ff" />
            <stop offset="1" stopColor="#ffdeb2" />
          </linearGradient>
          <linearGradient id="cfEarth" x2=".8" y2=".6">
            <stop stopColor="#afc7e8" />
            <stop offset="1" stopColor="#608dc6" />
          </linearGradient>
          <linearGradient id="cfWing" x2=".86" y2=".6">
            <stop stopColor="#7bb6ff" />
            <stop offset="1" stopColor="#1847e4" />
          </linearGradient>
          <linearGradient id="cfPaper" x2=".45" y2=".87">
            <stop stopColor="white" />
            <stop offset="1" stopColor="#bcd5fd" />
          </linearGradient>
          <radialGradient id="cfSun">
            <stop stopColor="#ffdfa0" />
            <stop offset="1" stopColor="#ffce83" stopOpacity="0" />
          </radialGradient>
        </defs>
        <path fill="url(#cfAir)" d="M0 0h360v360H0z" />
        <circle fill="url(#cfSun)" cx="295" cy="200" r="171" />
        <circle fill="#fffbe8" cx="295" cy="200" r="47" />
        <g fill="#fff" opacity=".74" className="cf-clouds">
          <path d="M-40 97Q-24 77 8 82C14 49 60 39 73 75Q88 71 98 87Q124 87 135 97Z" />
          <path d="M220 66Q230 56 254 55Q260 37 283 42C300 9 348 14 354 52Q390 48 409 66Z" />
          <path d="M303 171Q317 165 331 165Q340 147 364 152Q386 141 411 171Z" />
        </g>
        <path
          fill="#d6dbed"
          d="M0 244L45 237L65 241L96 215L168 261L220 228L247 238L315 191L360 209V360H0"
        />
        <path
          fill="#fff6e8"
          d="M288 210L315 191L360 209L345 212L324 204L330 220L311 202L305 209L304 206Z"
        />
        <path
          fill="url(#cfEarth)"
          d="M0 196L47 239L76 221L109 248L135 242L173 264L208 256L238 272L287 257L360 216V360H0"
        />
        <path fill="#83a8cf" d="M0 198L33 226L13 221L37 248L0 224Z" />
        <path
          fill="#f4f8ff"
          opacity=".81"
          d="M0 196L47 239L19 222L21 228L0 213ZM59 232L76 221L109 248L78 231L80 238L70 230Z"
        />
        <path
          fill="#436da6"
          d="M0 247C59 255 66 292 115 282Q209 306 259 278Q303 265 360 240V360H0Z"
        />
        <path
          fill="#264e86"
          d="M0 270Q43 270 93 302T202 312Q249 312 360 270V360H0Z"
        />
        <path
          fill="#132f61"
          d="M0 287Q110 342 194 326Q279 329 360 294V360H0Z"
        />
        <g fill="none" stroke="#3355af" strokeWidth="2.3" strokeLinecap="round">
          <path
            className="cf-trail"
            strokeDasharray="3 7"
            d="M-8 221C53 212 110 152 53 137C-9 124 17 230 126 187Q147 178 171 146"
          />
          <path
            d="M260 93q8 -2 13 5q3 -10 10 -11m-36 17q5 -1 9 3q1 -6 6 -7"
            opacity=".5"
          />
        </g>
        <g key={platform} className="cf-plane">
          <path fill="#15358d" d="M143 146L167 206L202 165L248 91Z" />
          <path fill="url(#cfWing)" d="M78 129L249 90L148 158Z" />
          <path fill="#3370f0" d="M166 205L167 161L248 91Z" />
          <path fill="url(#cfPaper)" d="M167 161L250 90L229 205Z" />
          <path fill="#fff" d="M78 129L250 90L144 150Z" />
          <path fill="#edf6ff" d="M167 161L250 90L202 183Z" />
        </g>
      </svg>
      <div className="cf-pin" key={platform}>
        <Net p={platform} />
      </div>
    </div>
  );
}
export function ChannelStep({ s, p, tip, change, heading }) {
  const a = s.accounts[p.a];
  const platform = a.p;
  return (
    <div className="cf-channels">
      <div className="cf-illustration">
        <ComposeFlight platform={platform} />
        <div className="cf-tip" aria-live="polite">
          <strong>{platform}</strong>
          <p>
            {a.mode === "Ready"
              ? tip
              : "Save a draft now. Check this account in Accounts before scheduling."}
          </p>
        </div>
      </div>
      <div className="cf-choice">
        {heading}
        <p>{s.name}</p>
        <div className="cf-list" role="group" aria-label="Post as">
          {s.accounts
            .map((account, i) => ({ account, i }))
            .sort(
              (x, y) =>
                (y.account.p === "Instagram") - (x.account.p === "Instagram"),
            )
            .map(({ account, i }) => (
              <button
                key={i}
                aria-label={
                  account.p +
                  " · " +
                  account.h +
                  (account.mode === "Ready" ? "" : " · " + account.mode)
                }
                aria-pressed={p.a === i}
                onClick={() => {
                  if (i !== p.a)
                    change({ a: i, format: p.art === 2 ? "Video" : "Post" });
                }}
              >
                <Net p={account.p} />
                <div className="grow">
                  <b>{account.p}</b>
                  <small>{account.h}</small>
                </div>
                {account.mode !== "Ready" && <small>{account.mode}</small>}
                <i>{p.a === i && <Check />}</i>
              </button>
            ))}
        </div>
      </div>
    </div>
  );
}
