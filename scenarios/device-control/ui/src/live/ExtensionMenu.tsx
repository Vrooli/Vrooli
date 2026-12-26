import { Puzzle } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { browserExtensions } from "../api/surfaces";
import { Sheet } from "../components/Feedback";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

export function ExtensionMenu() {
  const { t } = useTranslation();
  const [open, setOpen] = useState(false);
  const extensions = useQuery({
    queryKey: ["browser-extensions"],
    queryFn: ({ signal }) => browserExtensions(signal),
    enabled: open,
    staleTime: 30_000,
  });
  return (
    <>
      <button
        type="button"
        className="icon ghost"
        aria-label={t(strings.live.extensions)}
        title={t(strings.live.extensions)}
        onClick={() => setOpen(true)}
      >
        <Puzzle size={17} aria-hidden />
      </button>
      {open && (
        <Sheet title={t(strings.live.extensions)} close={() => setOpen(false)}>
          <div className="stack">
            <p>{t(strings.live.extensionsHint)}</p>
            {extensions.isLoading && <p role="status">{t(strings.common.loading)}</p>}
            {extensions.error && <p role="alert">{t(strings.live.extensionUnavailable)}</p>}
            {extensions.data?.extensions.length === 0 && <p>{t(strings.common.missing)}</p>}
            {extensions.data?.extensions.map((extension) => (
              <article key={extension.id} className="field stack tight">
                <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
                  {extension.icon && (
                    <img src={extension.icon} alt="" width={32} height={32} style={{ borderRadius: 8, flex: "none" }} />
                  )}
                  <div style={{ minWidth: 0 }}>
                    <strong>{extension.name}</strong>
                    <small style={{ display: "block" }}>{extension.description || extension.id}</small>
                  </div>
                </div>
                {extension.interface_url ? (
                  <a
                    className="button"
                    href={extension.interface_url}
                    target="_blank"
                    rel="noreferrer"
                    onClick={() => setOpen(false)}
                  >
                    {extension.interface_label || t(strings.live.openVault)}
                  </a>
                ) : (
                  <span>{t(strings.common.missing)}</span>
                )}
              </article>
            ))}
          </div>
        </Sheet>
      )}
    </>
  );
}
