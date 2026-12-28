import { ExtensionPopup } from "../../../extension-client/ExtensionPopup";
import { Pin, PinOff, Puzzle } from "lucide-react";
import { useQuery } from "@tanstack/react-query";
import { useState } from "react";
import { browserExtensions } from "../api/surfaces";
import { Sheet } from "../components/Feedback";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";

import { readPins, togglePin, sessionAvailability, type PopupSession, type ExtensionContext } from "../../../extension-client/availability";

export function ExtensionMenu({ context }: { context?: ExtensionContext }) {
  const { t } = useTranslation();
  const [active, setActive] = useState<{ name: string; session: PopupSession }>();
  const [failed, setFailed] = useState(false);
  const [opening, setOpening] = useState(false);
  const [pins, setPins] = useState(readPins);
  const [open, setOpen] = useState(false);
  const extensions = useQuery({
    queryKey: ["browser-extensions"],
    queryFn: ({ signal }) => browserExtensions(signal),
    enabled: open || pins.length > 0,
    staleTime: 30_000,
  });
  async function launch(id: string) {
    if (opening) return;
    if (!context?.openPopup || !context.managed_extensions?.[id]) {
      setOpen(true);
      return;
    }
    setFailed(false);
    setOpening(true);
    try {
      const session = await context.openPopup(id);
      setOpen(false);
      setActive({ name: extensions.data?.extensions.find(item => item.id === id)?.name || id, session });
    } catch {
      setFailed(true);
      setOpen(true);
    } finally {
      setOpening(false);
    }
  }
  return (
    <>
      {extensions.data?.extensions.filter(item => item.popup && pins.includes(item.id)).map(item =>
        <button key={item.id} type="button" className="icon ghost" aria-label={item.name} title={item.name}
          onClick={() => launch(item.id)}>
          {item.icon ? <img src={item.icon} alt="" width={18} height={18} /> : <Puzzle size={17} aria-hidden />}
        </button>
      )}
      <button
        type="button"
        className="icon ghost"
        aria-label={t(strings.live.extensions)}
        title={t(strings.live.extensions)}
        onClick={() => setOpen(true)}
      >
        <Puzzle size={17} aria-hidden />
      </button>
      {active && <ExtensionPopup {...active} failed={t(strings.live.extensionFailed)} closeLabel={t(strings.common.close)}
        refreshLabel={t(strings.common.refresh)} close={() => setActive(undefined)} />}
      {open && (
        <Sheet title={t(strings.live.extensions)} close={() => setOpen(false)}>
          <div className="stack">
            {failed && <p role="alert">{t(strings.live.extensionFailed)}</p>}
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
                {context && <small>{t(strings.live[sessionAvailability(context, extension).label])}
                  {context.managed_extensions?.[extension.id] && " · v" + context.managed_extensions[extension.id]}</small>}
                {extension.popup && <div className="row">
                  <button type="button" disabled={!context?.openPopup || !context.managed_extensions?.[extension.id]}
                    onClick={() => launch(extension.id)}>{t(strings.live.extensionOpen)}</button>
                  <button type="button" className="icon ghost" onClick={() => setPins(togglePin(pins, extension.id))}
                    aria-label={t(pins.includes(extension.id) ? strings.live.extensionUnpin : strings.live.extensionPin)}>
                    {pins.includes(extension.id) ? <PinOff size={16} /> : <Pin size={16} />}
                  </button>
                </div>}
                {extension.interface_url ? (
                  <a
                    className="ghost"
                    href={extension.interface_url}
                    target="_blank"
                    rel="noreferrer"
                    onClick={() => setOpen(false)}
                  >
                    {extension.interface_label || extension.name}
                  </a>
                ) : (
                  <span>{t(extension.interface_label ? strings.live.extensionRouteHint : strings.common.missing)}</span>
                )}
              </article>
            ))}
          </div>
        </Sheet>
      )}
    </>
  );
}
