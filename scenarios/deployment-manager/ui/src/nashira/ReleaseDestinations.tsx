import { useState } from "react";
import { Link } from "react-router-dom";
import type { Build } from "./builds";
import "./releaseDestinations.css";

import { names } from "./releaseTargets";

export function ReleaseDestinations({
  run,
  choose,
}: {
  run: Build;
  choose: (platforms: string[]) => void;
}) {
  const downloads = run.platforms.filter((p) => names[p]);
  const ready = downloads.filter((id) =>
    run.tracks.some(
      (t) => t.id === id && t.state === "completed" && t.artifacts?.length,
    ),
  );
  const [picked, setPicked] = useState(ready);
  const stores = run.platforms.filter((id) => id === "android" || id === "ios");
  if (!stores.length && downloads.length < 2) return null;
  return (
    <div className="release-paths">
      {stores.map((id) => (
        <Link
          key={id}
          className="b sm"
          to={
            "?" +
            new URLSearchParams({
              page: "stores",
              app: run.scenario,
              shop: id === "android" ? "play" : "ios",
            }).toString()
          }
        >
          {id === "android" ? "Google Play setup" : "App Store setup"}
        </Link>
      ))}
      {ready.length > 0 && (
        <details>
          <summary>Review desktop downloads separately</summary>
          <p>Keep the shared test results. Leave other platforms for later.</p>
          <div>
            {downloads.map((id) => (
              <label key={id}>
                <input
                  type="checkbox"
                  checked={picked.includes(id)}
                  disabled={!ready.includes(id)}
                  onChange={() =>
                    setPicked(
                      picked.includes(id)
                        ? picked.filter((p) => p !== id)
                        : [...picked, id],
                    )
                  }
                />
                {names[id]}
                {ready.includes(id) ? "" : " · No package"}
              </label>
            ))}
          </div>
          <button
            type="button"
            className="b"
            disabled={!picked.length || picked.length === run.platforms.length}
            onClick={() => choose(downloads.filter((p) => picked.includes(p)))}
          >
            Review selected downloads
          </button>
        </details>
      )}
    </div>
  );
}

export function PlatformSetup({ run }: { run: Build }) {
  return (
    <>
      <p>
        Website signing currently prepares a Linux x64 AppImage. For other
        downloads, choose an approved candidate or prepare a store submission.
      </p>
      <div className="release-paths">
        {run.platforms.includes("windows") && (
          <Link
            className="b"
            to={
              "?page=stores&app=" +
              encodeURIComponent(run.scenario) +
              "&shop=win"
            }
          >
            Microsoft Store setup
          </Link>
        )}
        {run.platforms.includes("macos") && (
          <Link
            className="b"
            to={
              "?page=stores&app=" +
              encodeURIComponent(run.scenario) +
              "&shop=mac"
            }
          >
            Mac App Store setup
          </Link>
        )}
      </div>
    </>
  );
}
