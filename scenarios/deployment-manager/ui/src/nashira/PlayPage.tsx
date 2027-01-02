import { ArrowLeft, Copy, ExternalLink } from "lucide-react";
import { useState } from "react";
import { AppIcon } from "./BusinessScope";
import type { StorePage, PageField } from "./shops";

function CopyRow({ label, value }: PageField) {
  const [message, setMessage] = useState("");
  async function copy() {
    if (!value) return;
    try {
      await navigator.clipboard.writeText(value);
      setMessage("Copied");
    } catch {
      setMessage("Select the text to copy it manually.");
    }
  }
  return (
    <div className="page-copy">
      <span>
        <small>{label}</small>
        {value || "Check in Listing"}
        <small role="status">{message}</small>
      </span>
      {value && (
        <button
          className="b"
          aria-label={"Copy " + label}
          onClick={() => void copy()}
        >
          <Copy size={16} />
          Copy
        </button>
      )}
    </div>
  );
}

export function PlayPage({
  app,
  name,
  data,
  back,
  edit,
}: {
  app: string;
  name: string;
  data: StorePage;
  back: () => void;
  edit: () => void;
}) {
  const answered = data.answers.filter((a) => a.value);
  return (
    <section className="turn office">
      <header className="th">
        <button className="x2" aria-label="Back to Google Play" onClick={back}>
          <ArrowLeft />
        </button>
        <span>Your part · Google Play</span>
      </header>
      <div className="tcard store-page" key={data.revision}>
        <AppIcon id={app} size={48} />
        <h1>{name} at Google</h1>
        <p>
          Check the package ID against your signed Android build.
        </p>
        <ol className="line tl">
          <li className="now">
            <b>Make the app’s page</b>
          </li>
          <li>
            <b>Review data safety and content rating</b>
            <small>
              {answered.length} of {data.answers.length} answers saved
            </small>
          </li>
          <li>
            <b>Pick the category</b>
          </li>
        </ol>
        <div className="page-sheet">
          {data.fields.slice(0, 1).map((f) => (
            <CopyRow key={f.label} {...f} />
          ))}
          <CopyRow
            label="Answers"
            value={answered
              .map((f) => f.label + "\n" + (f.value ?? ""))
              .join("\n\n")}
          />
          <details>
            <summary>More listing details</summary>
            {data.fields.slice(1).map((f) => (
              <CopyRow key={f.label} {...f} />
            ))}
            {data.answers
              .filter((a) => !a.value)
              .map((a) => (
                <CopyRow key={a.label} {...a} />
              ))}
          </details>
        </div>
        <div className="page-actions">
          <a
            className="b pri"
            href="https://play.google.com/console/"
            target="_blank"
            rel="noreferrer"
          >
            <ExternalLink size={17} />
            Open Google
          </a>
          <button className="b" onClick={edit}>
            Edit listing
          </button>
          <button className="x2" onClick={back}>
            Later
          </button>
        </div>
      </div>
    </section>
  );
}
