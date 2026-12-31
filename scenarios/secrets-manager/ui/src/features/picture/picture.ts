import { askPlaces } from "../asking/askWords";
import type { AccessRequest, Agent, Grant, ProjectCredential, VaultItem } from "../../lib/passwordManagerApi";
import { activeGrants, groupAgents, whereTheAgentIs } from "../agents/agents";
import { credentialConfigured } from "../../lib/credentialStatus";

// The design's picture, as data. The plain picture "shows the same facts as
// cards"; the 3D scene draws this same model. Nothing here reads the DOM or
// a renderer, so the picture can be read and tested without one.
//
// final/SPEC.md: the orange star is Only you, and each small door on it is one
// login or key. A planet is one agent, and each door on it is something that
// agent may open. The train around the star is keys every agent may use. A
// saucer is an agent asking you for something.
//
// Door shapes: "arched for a login, square for a key, wide and low for a card,
// folded corner for a note."

export type DoorShape = "arched" | "square" | "wide" | "folded";

export function doorShape(type: string): DoorShape {
  switch (type) {
    case "card":
      return "wide";
    case "secure_note":
    case "note":
      return "folded";
    case "password":
    case "api_credential":
    case "ssh":
    case "totp":
      return "square";
    default:
      return "arched";
  }
}

export type PictureDoor = {
  id?: string;
  inside?: boolean;
  name: string;
  shape: DoorShape;
  rings: boolean;
  // Where the door comes from. A door with no `from` is one of your own logins
  // in the personal vault; `from: "credential"` is a project credential
  // declared by the host authority. The picture keeps the two apart so the
  // star never presents a project key as one of your personal logins.
  from?: "credential";
  // Set on a project credential: whether the authority holds a value for it.
  configured?: boolean;
  // The informational status flag carried by the declaration, shown as a chip.
  // It never causes any rotation, purge or delete.
  attention?: string;
};
export type PicturePlanet = {
  helpers?: string[];
  finishedJobs?: number;
  id: string;
  name: string;
  status: string;
  kind: PlanetKind;
  where: string;
  doors: PictureDoor[];
  asking: number;
};
export type PictureAsk = { id: string; name: string; places: string[] };

// The design's "What things mean": a planet is an agent; a new agent not let in
// yet is a rocket; a stopped agent is a grey planet.
export type PlanetKind = "planet" | "rocket" | "stopped";

export function planetKind(status: string): PlanetKind {
  if (status === "new") return "rocket";
  if (status === "stopped") return "stopped";
  return "planet";
}

export type PictureModel = {
  // The star: your own logins and keys, and the project credentials declared by
  // the host authority. Both are yours, so both are on the star; the picture
  // still shows them as separate groups so "your logins" and "project
  // credentials" are never confused.
  star: { doors: PictureDoor[]; credentials?: PictureDoor[] };
  // The train: keys every agent may use.
  train: PictureDoor[];
  apps?: { name: string; place: string }[];
  // One planet per agent, with the doors it may open.
  planets: PicturePlanet[];
  // The saucers: agents asking you for something, and the doors they want.
  asking: PictureAsk[];
};

// starDoors is every door on the star, in the order the world draws them:
// your own logins first, then the project credentials. Every star count uses
// this so a surface can never report "0" while project credentials exist.
export function starDoors(model: PictureModel): PictureDoor[] {
  return [...model.star.doors, ...(model.star.credentials ?? [])];
}

// A project credential as the picture draws it: a square key on the star, with
// the informational status flag it carries.
export function credentialDoor(row: ProjectCredential): PictureDoor {
  return {
    name: row.label || `${row.identity} · ${row.field}`,
    shape: "square",
    rings: false,
    from: "credential",
    configured: credentialConfigured(row),
    ...(row.attention ? { attention: row.attention } : {}),
  };
}

// buildPicture turns the real logins, grants, asks and planets into the picture.
// It never invents an agent, a door or an ask; with nothing shared, the star
// still holds your own doors and the sky is empty. Project credentials declared
// by the host authority are drawn as their own group on the star, so the world
// reflects the full credential set even when the personal vault is empty.
export function buildPicture(input: {
  items: VaultItem[];
  grants: Grant[];
  requests: AccessRequest[];
  planets: Agent[];
  itemNames: Map<string, string>;
  credentials?: ProjectCredential[];
}): PictureModel {
  const live = input.items.filter((item) => !item.trashed);

  const star: PictureDoor[] = [...live]
    .sort((a, b) => (b.use_count ?? 0) - (a.use_count ?? 0))
    .map((item) => ({ id: item.id, name: item.name, shape: doorShape(item.type), rings: false }));
  // Project credentials have values first, then the ones the authority has not
  // been given a value for, so the list leads with what is actually usable.
  const credentials: PictureDoor[] = [...(input.credentials ?? [])]
    .sort((a, b) => Number(credentialConfigured(b)) - Number(credentialConfigured(a)))
    .map(credentialDoor);
  const train: PictureDoor[] = live
    .filter((item) => item.who === "every_agent")
    .map((item) => ({ id: item.id, name: item.name, shape: doorShape(item.type), rings: false }));

  const active = activeGrants(input.grants);
  const parents = new Map(active.map((g) => [g.id, g.principal_id]));
  const apps = active
    .filter(
      (g) => ["scenario", "app"].includes(g.principal_type) && g.operations.includes("inject") && g.item_id,
    )
    .map((g) => ({ name: g.principal_id, place: input.itemNames.get(g.item_id || "") || "a key" }));
  const agents = groupAgents(input.grants, input.requests, input.itemNames, input.planets);
  const byID = new Map(live.map((item) => [item.id, item]));
  const planets: PicturePlanet[] = agents.map((agent) => {
    const worker = input.planets.find((candidate) => candidate.principal_id === agent.id);
    const inside = new Set(worker?.inside_item_ids);
    const helpers = Array.from(
      new Set(
        active
          .filter(
            (g) =>
              g.parent_grant_id &&
              parents.get(g.parent_grant_id) === agent.id &&
              g.principal_type === "agent" &&
              g.principal_id !== agent.id,
          )
          .map((g) => agents.find((a) => a.id === g.principal_id)?.name ?? g.principal_id),
      ),
    );
    const permitted = new Set(
      active
        .filter((grant) => grant.principal_type === "agent" && grant.principal_id === agent.id)
        .map((grant) => grant.item_id || ""),
    );
    const requested = input.requests
      .filter((request) => request.status === "pending" && request.requested_by === agent.id)
      .flatMap((request) => askPlaces(request).map((place) => place.itemId));

    // Keep distinct accounts even when their titles match. Small planets
    // display the requested doors first, then live sessions, then idle ones.
    const doors = Array.from(new Set([...requested, ...inside, ...permitted]), (id) => ({
      id: byID.get(id)?.id,
      name: id ? input.itemNames.get(id) || "a login" : "everything you allow",
      shape: doorShape(byID.get(id)?.type || "login"),
      rings: !permitted.has(id) && !inside.has(id),
      inside: inside.has(id),
    }));
    return {
      helpers,
      id: agent.id,
      name: agent.name,
      status: agent.status,
      kind: planetKind(agent.status),
      where: whereTheAgentIs(agent),
      doors,
      asking: agent.waiting,
      finishedJobs: worker?.finished_jobs ?? 0,
    };
  });

  const asking: PictureAsk[] = agents
    .filter((agent) => agent.waiting > 0)
    .map((agent) => ({
      id: agent.id,
      name: agent.name,
      places: input.requests
        .filter((request) => request.status === "pending" && request.requested_by === agent.id)
        .flatMap((request) =>
          askPlaces(request).map(({ itemId }) =>
            itemId ? input.itemNames.get(itemId) || "a login" : "everything you allow",
          ),
        ),
    }));

  return { star: { doors: star, credentials }, train, planets, asking, apps };
}

// The star alone — your own logins, the project credentials, and the keys every
// agent may use — for the Passwords page, where the design shows "the star". No
// grants are needed: the star is drawn from your items and the declared
// project credentials, so this asks nothing of the authority beyond the public
// inventory every surface already reads.
export function buildStarPicture(items: VaultItem[], credentials: ProjectCredential[] = []): PictureModel {
  return buildPicture({ items, credentials, grants: [], requests: [], planets: [], itemNames: new Map() });
}

// "Doors that don't match the search fold away": keep the doors whose name holds
// the words. An empty search folds nothing away.
export function filterDoors(doors: PictureDoor[], query: string): PictureDoor[] {
  const needle = query.trim().toLowerCase();
  if (!needle) return doors;
  return doors.filter((door) => door.name.toLowerCase().includes(needle));
}
