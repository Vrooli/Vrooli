/**
 * Read-only preview of the selected scenario's launch and installer appearance
 * plus license provenance readiness. Scenario owners customize appearance
 * through ui/desktop/desktop.json and artwork; release evidence comes from the
 * analyzer's explicit declarations and scenario-local LICENSE.
 */

import { useEffect, useState } from "react";
import {
  fetchDesktopPreview,
  getDesktopArtworkPreviewUrl,
  type DesktopLicenseProvenance,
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

const COLOR_LABELS: Record<(typeof COLOR_FIELDS)[number], string> = {
  splashBackgroundStart: "Background start",
  splashBackgroundEnd: "Background end",
  splashTextColor: "Text",
  splashAccentColor: "Accent",
};

const HEX_COLOR = /^#[0-9a-fA-F]{6}$/;

function safePalette(
  styling: Record<string, string> | undefined,
): Record<(typeof COLOR_FIELDS)[number], string> {
  const palette: Record<(typeof COLOR_FIELDS)[number], string> = {
    ...FALLBACK_COLORS,
  };
  if (!styling) return palette;
  for (const field of COLOR_FIELDS) {
    const value = styling[field]?.trim();
    if (value && HEX_COLOR.test(value)) {
      palette[field] = value;
    }
  }
  return palette;
}

function statusLabel(status: DesktopLicenseProvenance["status"]): string {
  switch (status) {
    case "matched":
      return "Matched";
    case "ambiguous":
      return "Conflicting declarations";
    case "invalid":
      return "Needs attention";
    default:
      return "Missing";
  }
}

function declarationSummary(provenance: DesktopLicenseProvenance): string {
  const values = Array.from(
    new Set(
      (provenance.declarations ?? [])
        .map((declaration) => declaration.value.trim())
        .filter(Boolean),
    ),
  );
  return values.length > 0 ? values.join(", ") : "explicit publisher declaration";
}

export interface DesktopAppearancePreviewProps {
  scenarioName: string;
  /** True when the generator form will sign or publicly qualify this build. */
  signingEnabled?: boolean;
}

export function DesktopAppearancePreview({
  scenarioName,
  signingEnabled = false,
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
  const sharedDefaults = safePalette(preview?.default_styling);
  const overrides = preview?.styling_overrides ?? {};
  const splashSource =
    preview?.artwork.splash_source ??
    (preview?.artwork.splash ? "scenario" : "shared");
  const headerSource =
    preview?.artwork.installer_header_source ??
    (preview?.artwork.installer_header ? "scenario" : "unavailable");
  const sidebarSource =
    preview?.artwork.installer_sidebar_source ??
    (preview?.artwork.installer_sidebar ? "scenario" : "unavailable");
  const hasInstallerArtwork =
    headerSource !== "unavailable" || sidebarSource !== "unavailable";
  const provenance = preview?.license_provenance;
  const provenanceMatched = provenance?.status === "matched";

  return (
    <section
      aria-labelledby="desktop-appearance-title"
      className="min-w-0 rounded-lg border border-[color:var(--color-neutral-slate-800)] bg-app-surface/50 p-4"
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
        Launch and installer appearance resolves from shared desktop defaults
        plus optional overrides in <code>ui/desktop</code>. Remove custom files
        and regenerate to return to the shared defaults.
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
        <p
          role="alert"
          className="mt-3 break-words text-xs text-[color:var(--color-warning-yellow-400)]"
        >
          {error}
        </p>
      )}

      {preview && !loading && (
        <div className="mt-3 grid gap-3 sm:grid-cols-2">
          <div className="min-w-0 space-y-2">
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
                className={`relative break-words text-sm font-semibold ${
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
            <p className="text-[11px] text-app-muted-foreground">
              {splashSource === "scenario"
                ? "Scenario splash artwork"
                : "Shared splash branding"}
            </p>
          </div>

          <div className="min-w-0 space-y-2 text-xs text-app-muted-foreground">
            <div>
              <p className="font-medium text-[color:var(--color-neutral-slate-300)]">
                Palette
              </p>
              <ul className="mt-1 space-y-1.5">
                {COLOR_FIELDS.map((field) => {
                  const override = overrides[field]?.trim();
                  const isOverride = Boolean(override && HEX_COLOR.test(override));
                  return (
                    <li
                      key={field}
                      className="flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5"
                    >
                      <span
                        aria-hidden="true"
                        className="h-3 w-3 shrink-0 rounded-sm border border-app-border"
                        style={{ background: palette[field] }}
                      />
                      <span className="text-[color:var(--color-neutral-slate-300)]">
                        {COLOR_LABELS[field]}
                      </span>
                      <span className="font-mono">{palette[field]}</span>
                      {isOverride ? (
                        <span className="rounded-full border border-app-border px-1.5 py-0.5 text-[10px] text-[color:var(--color-primary-blue-200)]">
                          Scenario override · shared default{" "}
                          <span className="font-mono">
                            {sharedDefaults[field]}
                          </span>
                        </span>
                      ) : (
                        <span className="text-[10px]">Shared default</span>
                      )}
                    </li>
                  );
                })}
              </ul>
            </div>
            <div className="grid gap-2">
              <div>
                <p className="font-medium text-[color:var(--color-neutral-slate-300)]">
                  Windows installer
                </p>
                {hasInstallerArtwork ? (
                  <div className="mt-1 space-y-1.5">
                    <div className="flex flex-wrap items-center gap-2">
                      {headerSource !== "unavailable" && (
                        <img
                          src={getDesktopArtworkPreviewUrl(
                            preview.scenario,
                            "installerHeader.bmp",
                          )}
                          alt={
                            headerSource === "scenario"
                              ? "Custom installer header artwork"
                              : "Shared default installer header artwork"
                          }
                          className="h-9 max-w-full rounded-sm border border-app-border object-contain"
                        />
                      )}
                      {sidebarSource !== "unavailable" && (
                        <img
                          src={getDesktopArtworkPreviewUrl(
                            preview.scenario,
                            "installerSidebar.bmp",
                          )}
                          alt={
                            sidebarSource === "scenario"
                              ? "Custom installer sidebar artwork"
                              : "Shared default installer sidebar artwork"
                          }
                          className="h-20 max-w-full rounded-sm border border-app-border object-contain"
                        />
                      )}
                    </div>
                    {headerSource === "unavailable" ||
                    sidebarSource === "unavailable" ? (
                      <p>
                        Shared default installer artwork needs a scenario icon.
                      </p>
                    ) : null}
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

          {provenance && (
            <section
              aria-labelledby="desktop-license-title"
              className="min-w-0 rounded-md border border-app-border bg-app-surface/40 p-3 text-xs sm:col-span-2"
            >
              <div className="flex flex-wrap items-center justify-between gap-2">
                <h4
                  id="desktop-license-title"
                  className="font-medium text-[color:var(--color-neutral-slate-300)]"
                >
                  License provenance
                </h4>
                <span
                  className={`rounded-full border px-2 py-0.5 text-[11px] ${
                    provenanceMatched
                      ? "border-app-border text-[color:var(--color-success-green-300)]"
                      : "border-[color:var(--color-warning-amber-400)]/60 text-[color:var(--color-warning-amber-300)]"
                  }`}
                >
                  {statusLabel(provenance.status)}
                </span>
              </div>
              {provenanceMatched ? (
                <p className="mt-1 break-words text-app-muted-foreground">
                  Explicit declaration{" "}
                  <span className="font-mono">
                    {declarationSummary(provenance)}
                  </span>{" "}
                  matches{" "}
                  <span className="font-mono">
                    {provenance.notice?.origin ?? "the scenario LICENSE"}
                  </span>
                  .
                </p>
              ) : (
                <div className="mt-1 space-y-1 break-words">
                  <p className="text-[color:var(--color-warning-amber-300)]">
                    Public release readiness blocked: license provenance is{" "}
                    {provenance.status}.
                    {provenance.reason ? ` ${provenance.reason}` : ""}
                  </p>
                  <p className="text-app-muted-foreground">
                    Private unsigned previews remain available. Before signing,
                    publishing, or release qualification, record one explicit
                    publisher license declaration in{" "}
                    <code>.vrooli/service.json</code> (
                    <code>service.license</code>) and commit the scenario&apos;s
                    own <code>LICENSE</code>. Scenario-to-Desktop does not
                    choose a license for you. See{" "}
                    <code>docs/reference/license-provenance.md</code>.
                  </p>
                  {signingEnabled && (
                    <p className="text-[color:var(--color-warning-amber-300)]">
                      Signing is enabled for this build, so generation stays
                      blocked until provenance matches.
                    </p>
                  )}
                </div>
              )}
            </section>
          )}
        </div>
      )}
    </section>
  );
}
