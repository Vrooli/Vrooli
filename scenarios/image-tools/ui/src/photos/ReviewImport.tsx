import { useState } from "react";
import { RotateCcw } from "lucide-react";
import { Sheet } from "../app/controls";
import { explainError } from "../app/problems";
import { useWords } from "../app/words";
import type { Outcome } from "./imports";

export function ReviewImport({ result, close, retry }: { result: Outcome; close: () => void; retry: () => void }) {
  const w = useWords();
  const [limit, show] = useState(25);
  return (
    <Sheet title={w("Could not bring these in")} onClose={close}>
      <div className="tz-form tz-missed">
        <p>
          {result.done - result.skipped - result.failed} {w("added")} · {result.skipped} {w("already here")} ·{" "}
          {result.failed} {w("missed")}
        </p>
        {result.total > result.done && (
          <p>
            {result.total - result.done} {w("waiting")}
          </p>
        )}
        <button className="solid" onClick={retry}>
          <RotateCcw size={17} />
          {w(result.total > result.done ? "Resume import" : "Retry missed files")}
        </button>
        <p className="soft">{w("Only unconfirmed files will be sent again. Keep this tab open.")}</p>
        <ul>
          {result.missed.slice(0, limit).map(({ item, error }, index) => {
            const issue = explainError(error);
            return (
              <li key={index}>
                <bdi>{item.relative}</bdi>
                <small>{w(issue.message)}</small>
              </li>
            );
          })}
        </ul>
        {result.missed.length > limit && (
          <button className="line" onClick={() => show(limit + 25)}>
            {w("Show more")}
          </button>
        )}
      </div>
    </Sheet>
  );
}
