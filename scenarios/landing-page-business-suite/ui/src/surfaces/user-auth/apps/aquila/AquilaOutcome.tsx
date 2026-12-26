import { AccountGate, CreditMoon, DuskDefs, DuskFrame, FarRidges, NearRidge, SessionCard, Sky, Sun, Trail, useDuskIds } from './dusk';

const W = 360;
const H = 180;

/**
 * Outcome first: the session, running again under a full credit moon. The
 * account gate it came through stands back on the ridge.
 */
export function AquilaOutcome() {
  const ids = useDuskIds();
  return (
    <DuskFrame width={W} height={H} kind="aquila-sign-in-outcome">
      <DuskDefs ids={ids} />
      <Sky ids={ids} width={W} height={H} glowX={40} />
      <Sun ids={ids} cx={30} cy={128} r={14} />
      <FarRidges />
      <NearRidge />
      <Trail d="M70 150 C104 160 140 158 168 146" lit />
      <AccountGate x={26} y={112} scale={1.15} />
      <CreditMoon ids={ids} cx={292} cy={50} r={24} cone={{ x1: 160, x2: 300, y: 150 }} />
      <SessionCard ids={ids} x={176} y={86} scale={1.6} live />
    </DuskFrame>
  );
}
