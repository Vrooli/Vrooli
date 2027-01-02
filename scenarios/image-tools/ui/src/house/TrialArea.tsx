import { useEffect, useState } from "react";
import { useWords } from "../app/words";
import { BrushCard, BrushSurface } from "../studio/Brush";
import { newPaint } from "../studio/paint";
import type { Size } from "../studio/model";
import "../studio/studio.css";

// A single Studio selection supplies both jobs. Draw on the local file so
// deciding what to repair never requires uploading another copy.
export function TrialArea({ file, done }: { file: File; done: (maskRef: string) => void }) {
  const w = useWords();
  const [src, source] = useState<string>();
  const [size, measure] = useState<Size>();
  const [paint, change] = useState(() => newPaint());
  const [broken, fail] = useState(false);
  useEffect(() => {
    const url = URL.createObjectURL(file);
    source(url);
    return () => URL.revokeObjectURL(url);
  }, [file]);
  return (
    <div className="scroll">
      <section className="ht-group ht-try-start">
        <h2>{w("Paint an area")}</h2>
        {broken && <p role="alert">{w("A picture could not be loaded.")}</p>}
        {src && (
          <div
            className="ht-trial-area"
            style={size ? { width: "min(100%, " + String((48 * size.width) / size.height) + "dvh)" } : undefined}
          >
            <img
              src={src}
              alt={file.name}
              draggable={false}
              onError={() => fail(true)}
              onLoad={({ currentTarget }) =>
                measure({ width: currentTarget.naturalWidth, height: currentTarget.naturalHeight })
              }
            />
            {size && <BrushSurface paint={paint} change={change} size={size} />}
          </div>
        )}
        {size && <BrushCard paint={paint} change={change} size={size} done={done} />}
      </section>
    </div>
  );
}
