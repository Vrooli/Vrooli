import { AccountGate, CreditMoon, DuskDefs, DuskFrame, FarRidges, NearRidge, SessionCard, Sky, Sun, Trail, useDuskIds } from './dusk';

const W = 360;
const H = 180;

/**
 * The session that stopped when the plan's sun set (left), the account gate
 * (centre) and the same session carrying on (right). The credit moon fills
 * and lights the path from the gate to the session.
 */
export function AquilaScene({ className = '' }: { className?: string }) {
  const ids = useDuskIds();
  return (
    <DuskFrame width={W} height={H} kind="aquila-sign-in" className={className}>
      <DuskDefs ids={ids} />
      <Sky ids={ids} width={W} height={H} glowX={70} />
      <Sun ids={ids} cx={64} cy={124} r={17} />
      <FarRidges />
      <NearRidge />
      <CreditMoon ids={ids} cx={250} cy={66} r={19} cone={{ x1: 196, x2: 312, y: 156 }} />
      <Trail d="M76 150 C104 158 134 158 160 153" />
      <Trail d="M200 153 C232 160 262 158 290 150" lit />
      <SessionCard ids={ids} x={14} y={112} />
      <AccountGate x={156} y={104} scale={1.4} />
      <SessionCard ids={ids} x={284} y={108} live />
    </DuskFrame>
  );
}
