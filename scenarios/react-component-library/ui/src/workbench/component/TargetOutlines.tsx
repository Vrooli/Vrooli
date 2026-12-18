import type { SubjectBox } from "./fixtureChecks";
import "./incontext.css";

/**
 * Outlines the undersized touch targets the harness reported for one fixture.
 * Boxes are relative to the subject's top-left corner; `origin` is where that
 * corner sits inside the positioned parent (0, 0 when the parent is cropped to
 * the subject). It decides nothing: with no boxes it draws nothing.
 */
export function TargetOutlines({
  boxes,
  origin = { x: 0, y: 0 },
}: {
  boxes: readonly SubjectBox[];
  origin?: { x: number; y: number };
}) {
  if (boxes.length === 0) return null;
  return (
    <div className="ic-marks" aria-hidden data-testid="target-outlines">
      {boxes.map((box, index) => (
        <span
          key={`${index}-${box.x}-${box.y}`}
          className="ic-mark is-amber"
          style={{
            left: `${Math.round(origin.x + box.x)}px`,
            top: `${Math.round(origin.y + box.y)}px`,
            width: `${Math.max(1, Math.round(box.width))}px`,
            height: `${Math.max(1, Math.round(box.height))}px`,
          }}
        />
      ))}
    </div>
  );
}
