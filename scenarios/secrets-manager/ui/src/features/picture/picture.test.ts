import { describe, expect, it } from "vitest";
import type { AccessRequest, Agent, Grant, ProjectCredential, VaultItem } from "../../lib/passwordManagerApi";
import { buildPicture, buildStarPicture, doorShape, filterDoors, planetKind, starDoors } from "./picture";

function item(overrides: Partial<VaultItem>): VaultItem {
  return {
    id: "i",
    vault_id: "personal",
    type: "login",
    name: "Login",
    tags: [],
    favorite: false,
    trashed: false,
    revision: 1,
    created_at: "",
    updated_at: "",
    ...overrides,
  };
}

const ITEMS: VaultItem[] = [
  item({ id: "i1", name: "GitHub", type: "login" }),
  item({ id: "i2", name: "Visa", type: "card" }),
  item({ id: "i3", name: "Shared key", type: "login", who: "every_agent" }),
  item({ id: "i4", name: "Trashed", type: "login", trashed: true }),
];

const GRANTS: Grant[] = [
  {
    id: "g1",
    vault_id: "personal",
    item_id: "i1",
    principal_type: "agent",
    principal_id: "agent-echo",
    selector_mode: "current_snapshot",
    members: [],
    operations: ["use"],
    expires_at: "2099-01-01T00:00:00Z",
    status: "active",
  },
];

const REQUESTS: AccessRequest[] = [
  {
    id: "r1",
    grant_id: "",
    item_id: "i1",
    operation: "use",
    request_digest: "d",
    status: "pending",
    requested_by: "agent-echo",
    created_at: "",
    expires_at: "",
  },
];

const PLANETS: Agent[] = [
  {
    id: "p1",
    workspace_id: "local",
    tool: "claude",
    project: "demo",
    principal_id: "agent-echo",
    name: "Echo",
    status: "named",
    created_at: "",
  },
];

const NAMES = new Map(ITEMS.map((entry) => [entry.id, entry.name]));

describe("the picture's door shapes", () => {
  // [REQ:SEC-PICTURE-001]
  it("follows the design: a login is arched, a key is square, a card is wide, a note is folded", () => {
    expect(doorShape("login")).toBe("arched");
    expect(doorShape("totp")).toBe("square");
    expect(doorShape("ssh")).toBe("square");
    expect(doorShape("card")).toBe("wide");
    expect(doorShape("secure_note")).toBe("folded");
  });
});

describe("buildPicture", () => {
  // [REQ:SEC-PICTURE-001]
  it("puts your own logins on the star and leaves the bin out", () => {
    const model = buildPicture({ items: ITEMS, grants: [], requests: [], planets: [], itemNames: NAMES });
    expect(model.star.doors.map((door) => door.name)).toEqual(["GitHub", "Visa", "Shared key"]);
    expect(model.star.doors.find((door) => door.name === "Visa")?.shape).toBe("wide");
  });

  // [REQ:SEC-PICTURE-001]
  it("puts the keys every agent may use on the train", () => {
    const model = buildPicture({ items: ITEMS, grants: [], requests: [], planets: [], itemNames: NAMES });
    expect(model.train.map((key) => key.name)).toEqual(["Shared key"]);
  });

  // [REQ:SEC-PICTURE-001]
  it("makes one planet per agent, with a door for each login it may open", () => {
    const model = buildPicture({
      items: ITEMS,
      grants: GRANTS,
      requests: REQUESTS,
      planets: PLANETS,
      itemNames: NAMES,
    });
    expect(model.planets).toHaveLength(1);
    expect(model.planets[0]?.name).toBe("Echo");
    expect(model.planets[0]?.doors.map((door) => door.name)).toEqual(["GitHub"]);
    expect(model.planets[0]?.asking).toBe(1);
  });

  // [REQ:SEC-PICTURE-001]
  it("raises a saucer for an agent that is asking, naming the doors it wants", () => {
    const model = buildPicture({
      items: ITEMS,
      grants: GRANTS,
      requests: REQUESTS,
      planets: PLANETS,
      itemNames: NAMES,
    });
    expect(model.asking).toHaveLength(1);
    expect(model.asking[0]?.name).toBe("Echo");
    expect(model.asking[0]?.places).toEqual(["GitHub"]);
  });

  // [REQ:SEC-PICTURE-001]
  it("invents nothing: with nothing shared the star holds your doors and the sky is empty", () => {
    const model = buildPicture({
      items: [item({ id: "only", name: "Solo" })],
      grants: [],
      requests: [],
      planets: [],
      itemNames: new Map([["only", "Solo"]]),
    });
    expect(model.star.doors.map((door) => door.name)).toEqual(["Solo"]);
    expect(model.planets).toEqual([]);
    expect(model.asking).toEqual([]);
    expect(model.train).toEqual([]);
  });

  // [REQ:SEC-PICTURE-005]
  it("shows a new agent as a rocket and a stopped agent as a grey planet", () => {
    const planets: Agent[] = [
      {
        id: "p2",
        workspace_id: "local",
        tool: "claude",
        project: "x",
        principal_id: "agent-new",
        name: "Fresh",
        status: "new",
        created_at: "",
      },
      {
        id: "p3",
        workspace_id: "local",
        tool: "claude",
        project: "y",
        principal_id: "agent-old",
        name: "Old",
        status: "stopped",
        created_at: "",
      },
    ];
    const model = buildPicture({ items: ITEMS, grants: [], requests: [], planets, itemNames: NAMES });
    expect(model.planets.find((planet) => planet.id === "agent-new")?.kind).toBe("rocket");
    expect(model.planets.find((planet) => planet.id === "agent-old")?.kind).toBe("stopped");
  });

  // [REQ:SEC-PICTURE-005]
  it("shows a door mat for what an agent may open and a doorbell for what it is asking for", () => {
    const model = buildPicture({
      items: ITEMS,
      grants: GRANTS,
      requests: REQUESTS,
      planets: PLANETS,
      itemNames: NAMES,
    });
    const mat = model.planets
      .find((planet) => planet.id === "agent-echo")
      ?.doors.find((door) => door.name === "GitHub");
    expect(mat?.rings).toBe(false);

    const asked = [
      {
        id: "r2",
        grant_id: "",
        item_id: "i2",
        operation: "use",
        request_digest: "d",
        status: "pending",
        requested_by: "agent-echo",
        created_at: "",
        expires_at: "",
      },
    ];
    const bell = buildPicture({
      items: ITEMS,
      grants: [],
      requests: asked,
      planets: PLANETS,
      itemNames: NAMES,
    })
      .planets.find((planet) => planet.id === "agent-echo")
      ?.doors.find((door) => door.name === "Visa");
    expect(bell?.rings).toBe(true);
  });

  // [REQ:SEC-PICTURE-005]
  it("turns an agent's status into the design's shape", () => {
    expect(planetKind("new")).toBe("rocket");
    expect(planetKind("stopped")).toBe("stopped");
    expect(planetKind("named")).toBe("planet");
  });

  it("builds the star from items alone, asking nothing of the authority", () => {
    const model = buildStarPicture(ITEMS);
    expect(model.star.doors.map((door) => door.name)).toEqual(["GitHub", "Visa", "Shared key"]);
    expect(model.train.map((key) => key.name)).toEqual(["Shared key"]);
    expect(model.planets).toEqual([]);
  });
});

// The world must reflect the full credential set: with an empty personal vault
// the star still holds the project credentials, and they are kept apart from
// "your logins" rather than merged into them.
describe("the project credentials on the star", () => {
  const CREDENTIALS: ProjectCredential[] = [
    {
      identity: "vrooli/beta",
      field: "api-key",
      label: "Beta key",
      required: false,
      configured: false,
      state: "missing",
      attention: "rotation-advised",
    },
    {
      identity: "vrooli/alpha",
      field: "api-key",
      label: "Alpha key",
      required: true,
      configured: true,
      state: "configured",
    },
  ];

  it("puts the declared project credentials on the star, values first", () => {
    const model = buildPicture({
      items: [],
      grants: [],
      requests: [],
      planets: [],
      itemNames: new Map(),
      credentials: CREDENTIALS,
    });
    expect(model.star.doors).toEqual([]);
    expect(model.star.credentials?.map((door) => door.name)).toEqual(["Alpha key", "Beta key"]);
    expect(model.star.credentials?.every((door) => door.from === "credential")).toBe(true);
    expect(model.star.credentials?.find((door) => door.name === "Beta key")?.attention).toBe(
      "rotation-advised",
    );
    expect(model.star.credentials?.find((door) => door.name === "Alpha key")?.configured).toBe(true);
  });

  it("counts your logins and the project credentials together on the star", () => {
    const model = buildStarPicture(ITEMS, CREDENTIALS);
    expect(model.star.doors).toHaveLength(3);
    expect(starDoors(model).map((door) => door.name)).toEqual([
      "GitHub",
      "Visa",
      "Shared key",
      "Alpha key",
      "Beta key",
    ]);
  });
});

describe("filterDoors", () => {
  // [REQ:SEC-PICTURE-001]
  it("keeps only the doors whose name holds the words, and folds nothing when the search is empty", () => {
    const doors = [
      { name: "GitHub", shape: "arched" as const, rings: false },
      { name: "Figma", shape: "arched" as const, rings: false },
    ];
    expect(filterDoors(doors, "")).toHaveLength(2);
    expect(filterDoors(doors, "  ")).toHaveLength(2);
    expect(filterDoors(doors, "fig").map((door) => door.name)).toEqual(["Figma"]);
    expect(filterDoors(doors, "GITHUB").map((door) => door.name)).toEqual(["GitHub"]);
    expect(filterDoors(doors, "zzz")).toEqual([]);
  });
});

// [REQ:SEC-LIVE-001]
it("distinguishes live accounts with identical titles and prioritizes pending doors", () => {
  const items = [item({ id: "first", name: "Work" }), item({ id: "second", name: "Work", type: "ssh" })];
  const model = buildPicture({
    items,
    itemNames: new Map(items.map((entry) => [entry.id, entry.name])),
    grants: [],
    requests: REQUESTS.map((req) => ({ ...req, item_id: "first" })),
    planets: PLANETS.map((p) => ({ ...p, inside_item_ids: ["second"], finished_jobs: 3 })),
  });
  expect(model.planets[0]?.doors).toEqual([
    { id: "first", name: "Work", shape: "arched", rings: true, inside: false },
    { id: "second", name: "Work", shape: "square", rings: false, inside: true },
  ]);
  expect(model.planets[0]?.finishedJobs).toBe(3);
});

it("keeps a frequent login visible above the 240-door cutoff without changing the list", () => {
  const items = Array.from({ length: 241 }, (_, i) =>
    item({ id: String(i), name: String(i), use_count: i === 240 ? 8 : 0 }),
  );
  const picture = buildStarPicture(items);
  expect(picture.star.doors).toHaveLength(241);
  expect(picture.star.doors[0]?.name).toBe("240");
  expect(items[0]?.id).toBe("0");
});

it("shows delegated helpers and apps only for active grants", () => {
  const base = GRANTS[0];
  if (!base) throw new Error("Missing grant fixture");
  const model = buildPicture({
    items: ITEMS,
    requests: [],
    planets: PLANETS,
    itemNames: NAMES,
    grants: [
      base,
      { ...base, id: "child", principal_id: "helper", parent_grant_id: base.id },
      { ...base, id: "lost", principal_id: "lost", parent_grant_id: "revoked" },
      { ...base, id: "old", principal_id: "old", expires_at: "2000-01-01" },
      { ...base, id: "app", principal_id: "reports", principal_type: "scenario", operations: ["inject"] },
    ],
  });
  expect(model.planets.find((p) => p.id === base.principal_id)?.helpers).toEqual(["helper"]);
  expect(model.planets).toHaveLength(2);
  expect(model.apps).toEqual([{ name: "reports", place: "GitHub" }]);
});
