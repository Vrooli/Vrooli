/**
 * Read-only preview of the selected scenario's launch and installer appearance.
 * Scenario owners customize this through ui/desktop/desktop.json and artwork.
 */

import { useEffect, useState } from "react";
import {
  fetchDesktopPreview,
  getDesktopArtworkPreviewUrl,
  type DesktopPreview,
} from "../../lib/api";

const FALLBACK_COLORS = {
  splashBackgroundStart: "#17162f",
  splashBackgroundEnd: "#242043",
  splashTextColor: "#f8f6ff",
  splashAccentColor: "#ffcf70",
} as const;

const COLOR_FIELDS = [
  "splashBackgroundStart",
  "splashBackgroundEnd",
  "splashTextColor",
  "splashAccentColor",
] as const;

function safePalette(
  styling: Record<string, string>,
): Record<(typeof COLOR_FIELDS)[number], string> {
  const palette: Record<(typeof COLOR_FIELDS)[number], string> = {
    ...FALLBACK_COLORS,
  };
  for (const field of COLOR_FIELDS) {
    const value = styling[field]?.trim();
    if (value && /^#[0-9a-fA-F]{6}$/.test(value)) {
      palette[field] = value;
    }
  }
  return palette;
}

export interface DesktopAppearancePreviewProps {
  scenarioName: string;
}

export function DesktopAppearancePreview({
  scenarioName,
}: DesktopAppearancePreviewProps) {
  const [preview, setPreview] = useState<DesktopPreview | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const name = scenarioName.trim();

  useEffect(() => {
    if (!name) {
      setPreview(null);
      setError(null);
      setLoading(false);
      return;
    }
    let cancelled = false;
    setLoading(true);
    setError(null);
    fetchDesktopPreview(name)
      .then((result) => {
        if (!cancelled) setPreview(result);
      })
      .catch((reason: unknown) => {
        if (!cancelled) {
          setPreview(null);
          setError(
            reason instanceof Error
              ? reason.message
              : "Could not load desktop appearance preview",
          );
        }
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [name]);

  const palette = preview ? safePalette(preview.styling) : FALLBACK_COLORS;

  return (
    <section
      aria-labelledby="desktop-appearance-title"
      className="rounded-lg border border-[color:var(--color-neutral-slate-800)] bg-app-surface/50 p-4"
    >
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3
          id="desktop-appearance-title"
          className="text-sm font-medium text-[color:var(--color-neutral-slate-200)]"
        >
          Desktop appearance
        </h3>
        {preview && (
          <span className="rounded-full border border-app-border px-2 py-0.5 text-[11px] text-app-muted-foreground">
            {preview.customized ? "Scenario customization" : "Shared defaults"}
          </span>
        )}
      </div>
      <p className="mt-1 text-xs text-app-muted-foreground">
        Launch and installer appearance comes from{" "}
        <code>ui/desktop</code>. Remove custom files and regenerate to return to
        the shared defaults.
      </p>

      {!name && (
        <p className="mt-3 text-xs text-app-muted-foreground">
          Choose a scenario to preview its desktop appearance.
        </p>
      )}
      {loading && (
        <p role="status" className="mt-3 text-xs text-app-muted-foreground">
          Loading desktop appearance preview…
        </p>
      )}
      {error && (
        <p role="alert" className="mt-3 text-xs text-[color:var(--color-warning-yellow-400)]">
          {error}
        </p>
      )}

      {preview && !loading && (
        <div className="mt-3 grid gap-3 sm:grid-cols-2">
          <div
            className="relative flex min-h-28 flex-col justify-end overflow-hidden rounded-md border border-app-border p-3"
            style={{
              background: `linear-gradient(135deg, ${palette.splashBackgroundStart}, ${palette.splashBackgroundEnd})`,
              color: palette.splashTextColor,
            }}
          >
            {preview.artwork.splash ? (
              <img
                src={getDesktopArtworkPreviewUrl(preview.scenario, "splash.png")}
                alt="Custom splash artwork"
                className="absolute inset-0 h-full w-full object-cover"
              />
            ) : null}
            <span
              className={`relative text-sm font-semibold break-words ${
                preview.artwork.splash
                  ? "self-start rounded-sm bg-black/55 px-1.5 py-0.5"
                  : ""
              }`}
            >
              {preview.display_name || preview.scenario}
            </span>
            <span
              aria-hidden="true"
              className="relative mt-2 h-1 w-12 rounded-full"
              style={{ background: palette.splashAccentColor }}
            />
          </div>

          <div className="space-y-2 text-xs text-app-muted-foreground">
            <div>
              <p className="font-medium text-[color:var(--color-neutral-slate-300)]">
                Palette
              </p>
              <div className="mt-1 flex flex-wrap gap-2">
                {COLOR_FIELDS.map((field) => (
                  <span key={field} className="inline-flex items-center gap-1.5">
                    <span
                      aria-hidden="true"
                      className="h-3 w-3 rounded-sm border border-app-border"
                      style={{ background: palette[field] }}
                    />
                    <span className="font-mono">{palette[field]}</span>
                  </span>
                ))}
              </div>
            </div>
            <div className="grid gap-2">
              <div>
                <p className="font-medium text-[color:var(--color-neutral-slate-300)]">
                  Windows installer
                </p>
                {preview.artwork.installer_header || preview.artwork.installer_sidebar ? (
                  <div className="mt-1 flex flex-wrap items-center gap-2">
                    {preview.artwork.installer_header && (
                      <img
                        src={getDesktopArtworkPreviewUrl(
                          preview.scenario,
                          "installerHeader.bmp",
                        )}
                        alt="Custom installer header artwork"
                        className="h-9 max-w-40 rounded-sm border border-app-border object-contain"
                      />
                    )}
                    {preview.artwork.installer_sidebar && (
                      <img
                        src={getDesktopArtworkPreviewUrl(
                          preview.scenario,
                          "installerSidebar.bmp",
                        )}
                        alt="Custom installer sidebar artwork"
                        className="h-20 rounded-sm border border-app-border object-contain"
                      />
                    )}
                  </div>
                ) : (
                  <p className="mt-1">
                    Default branded header and sidebar are generated from this
                    palette and the scenario icon.
                  </p>
                )}
              </div>
            </div>
          </div>
        </div>
      )}
    </section>
  );
}
