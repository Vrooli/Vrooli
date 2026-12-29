import type { ReactNode } from "react";
import { ArrowLeft } from "lucide-react";
import { Desk } from "./Desk";
import { Facade } from "./Facade";
import { DeliveryArt } from "./DeliveryArt";

const covers: Record<string, [string, string]> = {
  site: ["blue", "Production"],
  wait: ["blue", "Production"],
  error: ["blue", "Production"],
  setup: ["blue", "Landing page"],
  mode: ["blue", "Landing page"],
  staging: ["blue", "Landing page"],
  access: ["blue", "Landing page"],
  app: ["gold", "Prepare a release"],
  store: ["rose", "First submission"],
  review: ["peach", "Final review"],
  checks: ["peach", "Customer checks"],
  submission: ["peach", "Store review"],
  done: ["mint", "Release receipt"],
  plugin: ["mint", "Deployment"],
  help: ["lilac", "Task permissions"],
};

type Props = {
  page: string;
  title: string;
  sub: string;
  back: () => void;
  backLabel?: string;
  count?: number;
  stub?: ReactNode;
  children: ReactNode;
  newSite?: boolean;
};

export function Folio({
  page,
  title,
  sub,
  back,
  backLabel = "The street",
  count,
  stub,
  children,
  newSite,
}: Props) {
  const [accent, tag] = covers[page] ?? ["gold", "Deployment"];
  const building = page === "staging" || (page === "setup" && newSite);
  return (
    <section className={"pg dm folio view-" + page}>
      <button className="back" onClick={back}>
        <ArrowLeft size={19} />
        {backLabel}
      </button>
      <div className="spread">
        <aside className={"cover " + accent}>
          <div className="covertxt">
            <b className="kicker2">{tag}</b>
            <h1>{title}</h1>
            <p>{sub}</p>
          </div>
          <div className="drawing" aria-hidden>
            {page === "store" ? (
              <Facade kind="store" />
            ) : accent === "blue" ? (
              <Facade kind={building ? "staging" : "live"} />
            ) : page === "plugin" ? (
              <DeliveryArt target="plugin" />
            ) : (
              <Desk kind={page} count={count} />
            )}
          </div>
          {stub}
        </aside>
        <div className="workarea">{children}</div>
      </div>
    </section>
  );
}
