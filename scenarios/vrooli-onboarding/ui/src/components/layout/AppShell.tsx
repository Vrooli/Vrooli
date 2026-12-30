import type { Inset } from "@vrooli/house-world";
import { type ReactNode, useEffect, useLayoutEffect, useRef, useState } from "react";
import { useComputers } from "../../hooks/useComputers";
import { useComputersLiveChanges } from "../../hooks/useComputersLive";
import { useLiveLibrary, useOverview } from "../../hooks/useLibrary";
import { usePicture } from "../../hooks/usePicture";
import { useWorld } from "../../hooks/useWorld";
import { LOCAL } from "../../api/answer";
import { selectors } from "../../consts/selectors";
import { t } from "../../i18n";
import { hasDarkSky } from "../../lib/house";
import { keepScroll, scrollFor, useHere } from "../../lib/router";
import { Elsewhere } from "../computers/Elsewhere";
import { WorldPicture } from "../house/Pictures";
import { Stage } from "../house/Stage";
import { Go } from "../pieces/controls";
import { Constellation } from "../pieces/icons";

export type Place = "home" | "apps" | "keys" | "rules" | "computers";

const PLACES: { id: Place; path: string }[] = [
  { id: "home", path: "/" },
  { id: "apps", path: "/apps" },
  { id: "keys", path: "/keys" },
  { id: "rules", path: "/rules" },
  { id: "computers", path: "/computers" },
];

/** Frame the house in the space the words actually leave, including after wrapping or rotation. */
function useCovered(panel: React.RefObject<HTMLElement>, sky = false): Inset {
  const [covered, setCovered] = useState<Inset>({ left: 0, bottom: 0 });
  useLayoutEffect(() => {
    const element = panel.current;
    const shell = element?.parentElement;
    if (!element || !shell) return;
    const measure = () => {
      const { offsetLeft, offsetWidth, offsetTop, offsetHeight } = element;
      const next: Inset = offsetLeft > 0
        ? { left: Math.max(offsetLeft + offsetWidth, sky ? shell.clientWidth * 0.53 : 0), bottom: 0, top: offsetTop < 74 ? offsetTop : undefined }
        : sky ? { left: 0, bottom: 0, top: offsetTop + offsetHeight }
          : { left: 0, bottom: shell.clientHeight - offsetTop };
      setCovered((now) => (now.left === next.left && now.top === next.top && now.bottom === next.bottom ? now : next));
    };
    measure();
    const watch = new ResizeObserver(measure);
    watch.observe(element);
    watch.observe(shell);
    return () => { watch.disconnect(); };
  }, [panel, sky]);
  return covered;
}

interface AppShellProps {
  /** Which of the five places this screen belongs to, if any. */
  place?: Place;
  /** The screen's own name, for the window. */
  title: string;
  wide?: boolean;
  first?: boolean;
  sky?: boolean;
  /** Changes when another screen is shown. */
  screenKey: string;
  children: ReactNode;
}

export function AppShell({ place, title, wide, first, sky, screenKey, children }: AppShellProps) {
  const here = useHere();
  const { data: overview } = useOverview();
  const { data: house, shown } = useWorld();
  const { scene, missing } = usePicture();
  const computers = useComputers();
  const cards = computers.data?.computers ?? [];
  const [near, setNear] = useState("");
  const panel = useRef<HTMLElement>(null);
  const covered = useCovered(panel, sky);
  useLiveLibrary(overview?.revision);
  useComputersLiveChanges(!first && computers.data !== undefined && !computers.data.unavailable);

  const product = house?.productName ?? "";
  const computer = overview?.computer?.name || cards.find((card) => card.target === here.target)?.name || "";
  useEffect(() => { document.title = [title, product].filter(Boolean).join(" · "); }, [title, product]);
  useLayoutEffect(() => {
    setNear("");
    if (panel.current) panel.current.scrollTop = scrollFor(screenKey);
  }, [screenKey]);

  const closeUp = near !== "" || scene.view?.at === "room" || scene.view?.at === "cellar";
  return (
    <div className="shell" data-wide={wide || undefined} data-first={first || undefined} data-sky={sky || undefined} data-close-up={closeUp || undefined} data-dark-sky={hasDarkSky(shown) || undefined} data-no-picture={missing || undefined}>
      <a className="skip" href="#screen" data-testid={selectors.shell.skip} onClick={(event) => { event.preventDefault(); panel.current?.querySelector("h1")?.focus(); }}>{t("nav.skip")}</a>
      <Stage covered={covered} near={near} onNear={setNear} />
      <header className="top">
        <Go to="/" className="mark" aria-label={product ? t("nav.homeOf", { product }) : t("nav.home")}><Constellation /></Go>
        {computer && (!first || here.target !== LOCAL) ? <Go to="/computers" target={LOCAL} className="computer" title={computer} data-testid={selectors.shell.computer}><span>{computer}</span></Go> : null}
        {first ? null : <Go to="/world" className="worldbutton" aria-label={t("nav.world")} data-testid={selectors.shell.world}><WorldPicture world={shown} width={60} height={60} /></Go>}
      </header>
      {first ? null : (
        <nav className="nav" aria-label={t("nav.label")} data-testid={selectors.shell.nav}>
          {PLACES.map(({ id, path }) => <Go key={id} to={path} target={id === "computers" ? LOCAL : undefined} aria-current={id === place ? "page" : undefined}>{t(`nav.${id}`)}</Go>)}
        </nav>
      )}
      <main id="screen" ref={panel} className="panel" data-testid={selectors.shell.panel} onScroll={(event) => { keepScroll(screenKey, event.currentTarget.scrollTop); }}>
        <div className="inner" key={screenKey}>
          <Elsewhere />
          {children}
        </div>
      </main>
      {near ? <button type="button" className="whole" onClick={() => { setNear(""); }}>{t("house.whole")}</button> : null}
    </div>
  );
}
