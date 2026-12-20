/**
 * One dusk scene per continuation situation (see ../illustration/dusk.tsx for
 * what each element means). Read left to right: the session that hit its
 * limit, what carries the work, and the session it lands in.
 */
import { Bridge, Cabin, CreditMoon, DuskDefs, DuskScene, Gate, Ridges, SessionCard, Sky, Sun, Trail } from "../illustration/dusk";
import { useDuskIds, type DuskIds } from "../illustration/duskIds";

export type IllustrationKind = "credits" | "local" | "key" | "handoff" | "topup" | "signin" | "active" | "wait" | "clear" | "unavailable";

const TRAIL = "M60 70 C112 92 222 92 276 66";
const CONE = { x1: 146, x2: 214, y: 88 };

interface SceneProps { ids: DuskIds; harness: string; destination: string; fill: number }

/** The plan's sun has set behind the ridge; the old session waits on the left. */
function Dusk({ ids, harness, night = false }: { ids: DuskIds; harness: string; night?: boolean }) {
  return <>
    <Sky ids={ids} glowX={96} night={night} />
    <Sun ids={ids} harness={harness} cx={98} cy={52} r={12} />
    <Ridges />
  </>;
}

function Credits({ ids, harness, destination }: SceneProps) {
  return <>
    <Dusk ids={ids} harness={harness} />
    <CreditMoon ids={ids} cx={180} cy={25} r={12} cone={CONE} />
    <Trail d={TRAIL} lit />
    <SessionCard ids={ids} x={8} y={46} state="dim" harness={harness} />
    <SessionCard ids={ids} x={276} y={42} harness={destination} ping />
  </>;
}

/** The moon fills with the amount chosen; the new session waits for it. */
function TopUp({ ids, harness, destination, fill }: SceneProps) {
  return <>
    <Dusk ids={ids} harness={harness} />
    <CreditMoon ids={ids} cx={180} cy={27} r={14} fill={0.08 + fill * 0.92} cone={fill > 0.2 ? CONE : undefined} lit />
    <Trail d={TRAIL} />
    <SessionCard ids={ids} x={8} y={46} state="dim" harness={harness} />
    <SessionCard ids={ids} x={276} y={42} state="waiting" harness={destination} />
  </>;
}

/** An account opens the gate; then the moon fills and the path lights. */
function SignIn({ ids, harness, destination, fill }: SceneProps) {
  return <>
    <Dusk ids={ids} harness={harness} />
    <CreditMoon ids={ids} cx={214} cy={26} r={12} fill={0.08 + fill * 0.92} lit={fill > 0.05} />
    <Trail d={TRAIL} />
    <Gate x={126} y={50} kind="account" />
    <SessionCard ids={ids} x={8} y={46} state="dim" harness={harness} />
    <SessionCard ids={ids} x={276} y={42} state="waiting" harness={destination} />
  </>;
}

function Local({ ids, harness }: SceneProps) {
  return <>
    <Sky ids={ids} glowX={168} />
    <Sun ids={ids} harness={harness} cx={74} cy={54} r={11} />
    <Ridges />
    <Trail d="M60 70 C96 86 130 84 150 80 M190 80 C220 84 248 82 276 66" lit />
    <Cabin ids={ids} x={148} y={40} />
    <SessionCard ids={ids} x={8} y={46} state="dim" harness={harness} />
    <SessionCard ids={ids} x={276} y={42} harness={harness} ping />
  </>;
}

function Key({ ids, harness, destination }: SceneProps) {
  return <>
    <Dusk ids={ids} harness={harness} />
    <Trail d={TRAIL} lit />
    <Gate x={152} y={50} kind="key" />
    <SessionCard ids={ids} x={8} y={46} state="dim" harness={harness} />
    <SessionCard ids={ids} x={276} y={42} harness={destination} ping />
  </>;
}

function Handoff({ ids, harness, destination }: SceneProps) {
  return <>
    <Sky ids={ids} glowX={70} />
    <Sun ids={ids} harness={harness} cx={70} cy={54} r={11} />
    <Ridges />
    <CreditMoon ids={ids} cx={168} cy={16} r={9} />
    <Bridge x1={62} x2={276} y={64} />
    <SessionCard ids={ids} x={8} y={44} state="dim" harness={harness} />
    <SessionCard ids={ids} x={276} y={40} harness={destination} ping />
  </>;
}

/** The moon crosses the sky as the backup window passes. */
function Active({ ids, harness, fill }: SceneProps) {
  const t = Math.max(0.04, Math.min(0.96, fill));
  // Quadratic arc from (40,62) over (168,-14) to (296,62).
  const x = (1 - t) ** 2 * 40 + 2 * (1 - t) * t * 168 + t ** 2 * 296;
  const y = (1 - t) ** 2 * 62 + 2 * (1 - t) * t * -14 + t ** 2 * 62;
  return <>
    <Sky ids={ids} glowX={x} night />
    <path d="M40 62 Q168 -14 296 62" className="dk-trail" />
    <Ridges />
    <CreditMoon ids={ids} cx={x} cy={y} r={10} />
    <Trail d={TRAIL} lit />
    <SessionCard ids={ids} x={8} y={46} state="dim" harness={harness} />
    <SessionCard ids={ids} x={276} y={42} harness={harness} />
  </>;
}

/** Night passes; the sun comes back where the plan resets. */
function Wait({ ids, harness }: SceneProps) {
  return <>
    <Sky ids={ids} glowX={300} night />
    <ellipse cx="300" cy="74" rx="70" ry="30" fill={`url(#${ids.rise})`} className="dk-horizon" />
    <path d="M34 66 Q168 -6 302 66" className="dk-trail" />
    <circle r="2.2" className="dk-star" style={{ offsetPath: 'path("M34 66 Q168 -6 302 66")', animation: "dk-cross 14s linear infinite" }} />
    <Sun ids={ids} harness={harness} cx={34} cy={60} r={10} />
    <Sun ids={ids} cx={302} cy={55} r={10} state="rising" />
    <Ridges />
    <SessionCard ids={ids} x={143} y={46} state="waiting" harness={harness} />
  </>;
}

function Clear({ ids, harness }: SceneProps) {
  return <>
    <Sky ids={ids} glowX={168} stars={false} />
    <Sun ids={ids} harness={harness} cx={168} cy={30} r={13} state="rising" />
    <Ridges />
    <SessionCard ids={ids} x={143} y={50} harness={harness} />
  </>;
}

function Unavailable({ ids, harness }: SceneProps) {
  return <>
    <Dusk ids={ids} harness={harness} night />
    <CreditMoon ids={ids} cx={180} cy={25} r={12} fill={0} lit={false} />
    <Trail d="M60 70 C100 84 140 86 168 84" broken />
    <Trail d="M60 74 C120 96 230 96 276 70" />
    <SessionCard ids={ids} x={8} y={46} state="dim" harness={harness} />
    <SessionCard ids={ids} x={276} y={42} state="waiting" harness={harness} />
  </>;
}

const SCENES: Record<IllustrationKind, (props: SceneProps) => React.JSX.Element> = {
  credits: Credits, topup: TopUp, signin: SignIn, local: Local, key: Key, handoff: Handoff, active: Active, wait: Wait, clear: Clear, unavailable: Unavailable,
};

export function RouteIllustration({ kind, harness, destination = harness, fill = 0, label }: { kind: IllustrationKind; harness: string; destination?: string; fill?: number; label: string }) {
  const ids = useDuskIds();
  const Scene = SCENES[kind];
  return <DuskScene label={label} kind={kind} className="pl-illustration">
    <DuskDefs ids={ids} />
    <Scene ids={ids} harness={harness} destination={destination} fill={fill} />
  </DuskScene>;
}
