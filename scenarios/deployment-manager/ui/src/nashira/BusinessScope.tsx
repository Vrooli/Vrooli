import { appName } from "./appNames";
import { appIcon } from "./icons";

export interface Props {
  scope: string;
  setScope: (key: string) => void;
  names: ReadonlyMap<string, string>;
}

export function AppIcon({ id, size = 24 }: { id: string; size?: number }) {
  return (
    <img
      key={id}
      alt=""
      width={size}
      height={size}
      src={appIcon(id)}
      onError={(event) => {
        event.currentTarget.hidden = true;
      }}
    />
  );
}

export function AppLabel({
  names,
  id,
  size = 24,
}: {
  names: Props["names"];
  id: string;
  size?: number;
}) {
  return (
    <>
      {names.has(id) && <AppIcon id={id} size={size} />}
      {appName(names, id)}
    </>
  );
}

export function Scope({
  apps,
  scope,
  setScope,
  names,
}: Props & { apps: string[] }) {
  return (
    <div className="chips" role="group" aria-label="Apps">
      <button aria-pressed={!scope} onClick={() => setScope("")}>
        All apps
      </button>
      {Array.from(new Set([...names.keys(), scope, ...apps]))
        .filter(Boolean)
        .map((id) => (
          <button
            key={id}
            aria-pressed={scope === id}
            onClick={() => setScope(id)}
          >
            <AppLabel id={id} names={names} />
          </button>
        ))}
    </div>
  );
}
