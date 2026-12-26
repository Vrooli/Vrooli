import { Camera, Hammer, PenLine, Tag } from "lucide-react";
import type { OfficeData } from "./officeState";

const agents = [
  ["pack", "Prepare a build", Hammer],
  ["pictures", "Change listing pictures", Camera],
  ["words", "Edit listing text", PenLine],
  ["price", "Change a price", Tag],
] as const;

export function OfficeAgents({
  rules,
  busy,
  save,
}: {
  rules: OfficeData["rules"];
  busy: boolean;
  save: (id: string, value: string) => void;
}) {
  return (
    <>
      <div className="crew">
        {agents.map(([k, t, Icon]) => (
          <div key={k}>
            <span className="seal">
              <Icon size={22} />
            </span>
            <b>{t}</b>
            <small>{rules[k] === "go" ? "Go ahead" : "Ask me"}</small>
          </div>
        ))}
      </div>
      <h2>What they may do alone</h2>
      <p className="mut wd">
        Opening a shop always needs your hand. Listing edits only change drafts.
      </p>
      <div className="rows">
        {agents.map(([id, label]) => (
          <div className="arow" key={id}>
            <span>
              <b>{label}</b>
            </span>
            <div className="seg sm" role="group" aria-label={label}>
              {["go", "ask"].map((value) => (
                <button
                  disabled={busy}
                  key={value}
                  aria-pressed={rules[id] === value}
                  onClick={() => save(id, value)}
                >
                  {value === "go" ? "Go ahead" : "Ask me"}
                </button>
              ))}
            </div>
          </div>
        ))}
      </div>
    </>
  );
}
