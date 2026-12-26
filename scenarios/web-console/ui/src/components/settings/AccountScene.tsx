/**
 * The account page's scene, in the dusk kit's language: this machine is the
 * cabin, always lit because local terminals, models and keys work without an
 * account. A Vrooli account is the gate on the ridge; once it is open the
 * credit moon above it fills with the balance and lights the path home.
 */
import { Cabin, CreditMoon, DuskDefs, DuskScene, Gate, Ridges, SessionCard, Sky, Trail } from "../illustration/dusk";
import { useDuskIds } from "../illustration/duskIds";

export function AccountScene({ connected, fill = 0, label }: { connected: boolean; fill?: number; label: string }) {
  const ids = useDuskIds();
  const level = connected ? Math.max(0.12, Math.min(1, fill)) : 0;
  return <DuskScene label={label} kind={connected ? "account-connected" : "account-signed-out"} className="account-scene">
    <DuskDefs ids={ids} />
    <Sky ids={ids} glowX={connected ? 236 : 96} />
    <Ridges />
    <CreditMoon ids={ids} cx={246} cy={24} r={13} fill={level} lit={connected} cone={connected ? { x1: 206, x2: 286, y: 84 } : undefined} />
    <Trail d="M110 80 C150 88 196 88 232 82" lit={connected} />
    <Cabin ids={ids} x={64} y={40} />
    <Gate x={230} y={50} kind="account" />
    <SessionCard ids={ids} x={8} y={50} w={44} h={30} state="live" />
  </DuskScene>;
}
