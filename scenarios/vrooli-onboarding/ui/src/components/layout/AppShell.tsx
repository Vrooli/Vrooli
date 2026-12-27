import { useMediaQuery } from "@vrooli/react-component-library/useMediaQuery/1";
import { type ReactNode, useEffect, useLayoutEffect, useRef, useState } from "react";
import { useCards } from "../../hooks/useComputers";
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
import { type Covered, Stage } from "../house/Stage";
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

/** Where words stand in the sky, the house is smaller and leaves them room. */
const SKY_SHARE = 0.53;

/** Smaller changes of the card do not move the house. */
const STEADY_PX = 32;

/** The picture goes on behind the round corners of the sheet. */
const CORNER_PX = 24;

/** How much of the picture the card covers, so the house can stand beside or above it. */
function useCovered(panel: React.RefObject<HTMLElement>, phone: boolean, sky = false): Covered {
  const [covered, setCovered] = useState<Covered>({ left: 0, bottom: 0 });
  useLayoutEffect(() => {
    const element = panel.current;
    if (!element) return;
    const measure = () => {
      const { left, width, top } = element.getBoundingClientRect();
      const next = sky ? { left: phone ? 0 : window.innerWidth * SKY_SHARE, bottom: 0 } : phone ? { left: 0, bottom: window.innerHeight - top - CORNER_PX } : { left: left + width, bottom: 0 };
      setCovered((now) => (Math.abs(now.left - next.left) + Math.abs(now.bottom - next.bottom) < STEADY_PX ? now : next));
    };
    measure();
    const watch = new ResizeObserver(measure);
    watch.observe(element);
    window.addEventListener("resize", measure);
    return () => {
      watch.disconnect();
      window.removeEventListener("resize", measure);
    };
  }, [panel, phone, sky]);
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
  const { scene } = usePicture();
  const cards = useCards();
  const [near, setNear] = useState("");
  const phone = useMediaQuery("(max-width: 699px)");
  const panel = useRef<HTMLElement>(null);
  const covered = useCovered(panel, phone, sky);
  useLiveLibrary(overview?.revision);

  const product = house?.productName ?? "";
  const computer = overview?.computer?.name || cards.find((card) => card.target === here.target)?.name || "";
  useEffect(() => { document.title = [title, product].filter(Boolean).join(" · "); }, [title, product]);
  useLayoutEffect(() => { if (panel.current) panel.current.scrollTop = scrollFor(screenKey); }, [screenKey]);

  const closeUp = near !== "" || scene.view?.at === "room" || scene.view?.at === "cellar";
  return (
    <div className="shell" data-wide={wide || undefined} data-first={first || undefined} data-sky={sky || undefined} data-close-up={closeUp || undefined} data-dark-sky={hasDarkSky(shown) || undefined}>
      <a className="skip" href="#screen" data-testid={selectors.shell.skip} onClick={(event) => { event.preventDefault(); panel.current?.querySelector("h1")?.focus(); }}>{t("nav.skip")}</a>
      <Stage covered={covered} near={near} onNear={setNear} />
      <header className="top">
        <Go to="/" className="mark" aria-label={product ? t("nav.homeOf", { product }) : t("nav.home")}><Constellation /></Go>
        {computer && !first ? <Go to="/computers" target={LOCAL} className="computer" data-testid={selectors.shell.computer}><span>{computer}</span></Go> : null}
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
