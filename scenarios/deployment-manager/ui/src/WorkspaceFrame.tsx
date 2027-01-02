import { AppShell } from "@vrooli/react-component-library/AppShell/1";
import {
  Store,
  Images,
  Package,
  Wallet,
  MessageCircle,
  FileBadge,
  ArrowRight,
  Send,
} from "lucide-react";
import { buildings, layout, panorama } from "./nashira/illustration";
import { type ReactNode, Suspense } from "react";
import { useSearchParams } from "react-router-dom";
import type { DeploymentProfile } from "./api/profiles";
import { destination, destinations } from "./nashira/destinations";
import type { WorkspaceAccessError } from "./nashira/shops";
import { Waiting } from "./nashira/feedback";

const tabs = [
  ["street", "Street", Store],
  ["listing", "Listing", Images],
  ["versions", "Versions", Package],
  ["money", "Money", Wallet],
  ["people", "People", MessageCircle],
  ["office", "Office", FileBadge],
] as const;

export function WorkspaceFrame({
  children,
  page,
  phone,
  dark,
  go,
  deploy,
  disabled,
}: {
  children: ReactNode;
  page: string;
  phone: boolean;
  dark: boolean;
  go: (page: string, app?: string) => void;
  deploy: () => void;
  disabled: boolean;
}) {
  const [params] = useSearchParams();
  function nav() {
    return (
      <nav className={phone ? "bot" : "side"} aria-label="Main">
        {tabs
          .filter(([id]) => !phone || id !== "office")
          .map(([id, title, Icon]) => (
            <button
              key={id}
              onClick={() => go(id)}
              aria-current={page === id ? "page" : undefined}
            >
              <Icon size={20} />
              <span>{title}</span>
            </button>
          ))}
      </nav>
    );
  }
  const brand = (
    <div className="top">
      <button
        className="logo"
        aria-label="Nashira, the street"
        onClick={() => go("street", "")}
      >
        <svg viewBox="0 0 40 40" width="30" height="30" aria-hidden="true">
          <path d="M4 16h32l-3 -9h-26z" fill="var(--sig)" />
          <path
            d="M4 16a4 4 0 0 0 8 0a4 4 0 0 0 8 0a4 4 0 0 0 8 0a4 4 0 0 0 8 0"
            fill="var(--sig2)"
          />
          <path
            d="M7 22v12h26v-12"
            fill="none"
            stroke="currentColor"
            strokeWidth="3.500"
          />
          <path
            d="M20 21l2 5l5 .4l-3.800 3.300l1.200 5l-4.400 -2.700l-4.400 2.700l1.200 -5l-3.800 -3.300l5 -.4z"
            fill="var(--sig)"
          />
        </svg>
        <b>Nashira</b>
      </button>
      {!phone && nav()}
      <span className="sp0" />
      <button
        className="b pri deploy-now"
        onClick={() => deploy()}
        disabled={disabled}
      >
        <Send size={17} />
        Deploy
      </button>
      {phone && (
        <button className="offb" onClick={() => go("office")}>
          <FileBadge size={20} />
          Office
        </button>
      )}
    </div>
  );
  return (
    <div id="stage">
      <div id="app" className={(phone ? "phn" : "wid") + (dark ? " dark" : "")}>
        <AppShell
          key={
            page === "money" || page === "people"
              ? page
              : JSON.stringify([
                  page,
                  ...["app", "profile", "shop", "part", "pick"].map((name) =>
                    params.get(name),
                  ),
                ])
          }
          title="Nashira"
          navigationMode="managed"
          navigationLabel="Workspace"
          navigation={phone ? nav() : brand}
          headerMode={phone ? "visible" : "hidden"}
          header={phone ? brand : undefined}
          mainMode="flush"
        >
          <Suspense
            fallback={
              <div className="pg">
                <Waiting>
                  {"Opening " +
                    (tabs.find(([id]) => id === page)?.[1] || "deployment") +
                    "…"}
                </Waiting>
              </div>
            }
          >
            {children}
          </Suspense>
        </AppShell>
      </div>
    </div>
  );
}

export function WorkspaceLocked({
  error,
  phone,
  fetching,
  retry,
}: {
  error: WorkspaceAccessError;
  phone: boolean;
  fetching: boolean;
  retry: () => void;
}) {
  const { signedOut, recovery, message } = error;
  const art = layout(
    buildings
      .slice(0, phone ? 3 : buildings.length)
      .map((b) => ({ ...b, building: b.roof })),
  );
  const width = art.reduce((w, p) => w + p.building.w + 24, 70);
  return (
    <section className="sky locked">
      <div className="sh">
        <h1>{message}</h1>
        <p>
          {signedOut
            ? "Open Nashira from your signed-in Vrooli workspace, then return here."
            : "Ask the workspace owner for Deployment Manager read access."}
        </p>
        {signedOut && /^https:\/\//.test(recovery) && (
          <a
            className="b pri"
            href={recovery}
            target="_blank"
            rel="noopener noreferrer"
          >
            Sign in
          </a>
        )}
        <button className="b" disabled={fetching} onClick={retry}>
          Check access
        </button>
      </div>
      <div
        className="locked-art"
        aria-hidden="true"
        dangerouslySetInnerHTML={{ __html: panorama(art, [], width) }}
      />
    </section>
  );
}

export function ProfilePicker({
  name,
  choices,
  back,
}: {
  name: string;
  choices: DeploymentProfile[];
  back: () => void;
}) {
  const [params, navigate] = useSearchParams();
  return (
    <section className="pg nar">
      <h1>Choose a deployment profile</h1>
      <p>Choose the saved setup for {name}.</p>
      <div className="rows">
        {choices.map((p) => {
          const kind = destination(p);
          return (
            <button
              key={p.id}
              className="arow"
              onClick={() => {
                const next = new URLSearchParams(params);
                next.set("profile", p.id);
                next.set("app", p.scenario);
                navigate(next);
              }}
            >
              <span>
                <b>
                  {p.name}
                  {kind ? " · " + destinations[kind].name : ""}
                </b>
                <small>{p.id}</small>
              </span>
              <ArrowRight />
            </button>
          );
        })}
      </div>
      <button className="b" onClick={back}>
        The street
      </button>
    </section>
  );
}
