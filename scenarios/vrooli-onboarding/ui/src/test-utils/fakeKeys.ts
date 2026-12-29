import { isRecord } from "../lib/values";
import { create, type MessageInitShape } from "@bufbuild/protobuf";
import { timestampFromDate } from "@bufbuild/protobuf/wkt";
import { Code, ConnectError, type ConnectRouter } from "@connectrpc/connect";
import { CredentialsService } from "@vrooli/proto-types/vrooli-onboarding/v1/credentials/credentials_pb";
import { type Key, KeySchema, KeysService, KeyState } from "@vrooli/proto-types/vrooli-onboarding/v1/keys/keys_pb";
import type { Computer } from "@vrooli/proto-types/vrooli-onboarding/v1/library/library_pb";
import { type PermissionDescriptorSchema, PermissionRegistryService } from "@vrooli/proto-types/vrooli-onboarding/v1/permissions/permissions_pb";

const hours = (count: number): Date => new Date(Date.now() - count * 3_600_000);

type KeyInit = Exclude<MessageInitShape<typeof KeySchema>, Key>;
const link = (id: string, name: string, required = false) => ({ id, name, required });

const FEW: KeyInit[] = [
  { logicalId: "voices", field: "value", name: "OpenRouter", line: "Bigger voices", state: KeyState.MISSING, startsWith: ["sk-or-"], obtainUrl: "https://openrouter.ai/keys", canCheck: true, wantedBy: [link("pan", "Pan")] },
  { logicalId: "agent", field: "value", name: "Claude Code", line: "Your own sign-in", state: KeyState.STORED, startsWith: ["sk-ant-"], canCheck: true, checkedAt: timestampFromDate(hours(6)), wantedBy: [link("aquila", "Aquila", true), link("letterbox", "Letterbox")] },
  { logicalId: "mail", field: "value", name: "Gmail", line: "Read and draft only", state: KeyState.STORED, wantedBy: [link("letterbox", "Letterbox", true)] },
  { logicalId: "code", field: "value", name: "GitHub", line: "Open pull requests", state: KeyState.REFUSED, startsWith: ["ghp_", "github_pat_"], obtainUrl: "https://github.com/settings/tokens", canCheck: true, checkedAt: timestampFromDate(hours(30)), wantedBy: [link("aquila", "Aquila")] },
];

export interface FakeKeysOptions {
  apps?: number;
  /** The key store does not answer. */
  locked?: boolean;
}

/** Keys and permissions in memory. It holds what was saved, so a test can look, and never says it by itself. */
export class FakeKeys {
  readonly keys: Key[];
  /** The record of a sheet made on the screens, when one was. */
  sheet?: { exportedAt: string; uncovered: string[] };
  /** What was stored, by the key's logical id. */
  readonly saved = new Map<string, string>([["agent", "sk-ant-made-up"], ["mail", "made-up"], ["code", "ghp_old"]]);
  readonly written: { id: string; revision: string; value: unknown }[] = [];
  revealed = 0;
  private sent = ["mini"];
  private readonly offered = [create(KeySchema, { logicalId: "openai", field: "api_key", name: "OpenAI", line: "For Codex", state: KeyState.MISSING, startsWith: ["sk-"] })];

  constructor(private readonly options: FakeKeysOptions, private readonly computer: () => Computer) {
    const apps = options.apps ?? 6;
    const more = Array.from({ length: apps > 24 ? Math.min(60, apps / 4) : 0 }, (_, i): KeyInit => ({ logicalId: `account-${i}`, field: "value", name: `Account ${i + 1}`, line: "One of many", state: i % 3 ? KeyState.STORED : KeyState.MISSING, wantedBy: [link(`made-up-${i}`, `App ${i + 1}`)] }));
    this.keys = (apps ? [...FEW, ...more] : []).map((key) => create(KeySchema, options.locked ? { ...key, state: KeyState.NOT_KNOWN, checkedAt: undefined } : key));
  }

  /** Keys that no app here wants are found by their address only. */
  private find(logicalId: string, field = "value"): Key {
    const key = [...this.keys, ...this.offered].find((one) => one.logicalId === logicalId && one.field === field);
    if (!key) throw new ConnectError("There is no such key", Code.NotFound);
    return key;
  }

  routes = (router: ConnectRouter): void => {
    router.service(KeysService, {
      listKeys: ({ logicalId, field }) => ({ computer: this.computer(), keys: logicalId || field ? [this.find(logicalId, field)] : this.keys, ownCount: 41, trouble: this.options.locked ? "The key store is locked" : "" }),
      checkKey: ({ logicalId }) => {
        const key = this.find(logicalId);
        key.state = this.saved.get(logicalId)?.includes("old") ? KeyState.REFUSED : KeyState.STORED;
        key.checkedAt = timestampFromDate(new Date());
        return { key };
      },
    });
    router.service(CredentialsService, {
      provisionCredential: ({ logicalId, field, value }) => {
        if (this.options.locked) throw new ConnectError("The key store is locked", Code.Unavailable);
        this.saved.set(logicalId, value);
        this.find(logicalId, field).state = KeyState.STORED;
        return { status: "stored", logicalId, field };
      },
      diagnoseCredentials: () => ({
        provider: this.options.locked
          ? { backend: "Login keyring", explanation: "Nobody has signed in on this computer's own screen since it started", fix: "Sign in there once, then look again" }
          : { backend: "Login keyring", available: true, writable: true },
        recovery: { receiptExists: true, exportedAt: hours(200).toISOString(), uncovered: ["voices:value"], sheet: this.sheet },
      }),
      revealCredential: ({ logicalId, field, confirmReveal }) => {
        if (!confirmReveal) throw new ConnectError("Say yes first", Code.FailedPrecondition);
        this.revealed += 1;
        return { logicalId, field, value: this.saved.get(logicalId) ?? "" };
      },
    });
    router.service(PermissionRegistryService, {
      listPermissions: () => ({ permissions: this.descriptors() }),
      readPermission: ({ permissionId }) => {
        const value = this.values()[permissionId.replace(/-\d+$/, "")];
        if (!value) throw new ConnectError("Its owner does not answer", Code.Unavailable);
        return { permissionId, valueJson: new TextEncoder().encode(JSON.stringify(value)) };
      },
      writePermission: ({ permissionId, expectedRevision, valueJson }) => {
        const value: unknown = JSON.parse(new TextDecoder().decode(valueJson));
        if (!isRecord(value) || typeof value.operation !== "string") throw new ConnectError("Missing operation", Code.InvalidArgument);
        this.written.push({ id: permissionId, revision: expectedRevision, value });
        this.sent = value.operation === "revoke" ? [] : ["mini"];
        return {};
      },
    });
  };

  private descriptors(): MessageInitShape<typeof PermissionDescriptorSchema>[] {
    if (!(this.options.apps ?? 6)) return [];
    const target = { machineId: "mini", nodeId: "mini", enrollmentGeneration: 1n };
    return [
      { id: "waits-1", owner: "letterbox", subjectKind: "pending-operator-decision", subjectId: "1", canRead: true },
      { id: "standing-1", owner: "aquila", subjectKind: "standing-grant", subjectId: "1", canRead: true },
      ...this.sent.flatMap(() => [
        { id: "sent-1", owner: "bridge", subjectKind: "sealed-credential-grant", subjectId: "g1", target, canRead: true, schemaVersion: "v1#3" },
        { id: "back-1", owner: "bridge", subjectKind: "credential-grant-revoke", subjectId: "g1", target, canWrite: true, schemaVersion: "v1/revoke#source=3;expected=3" },
      ]),
      { id: "send-1", owner: "bridge", subjectKind: "credential-grant-create", subjectId: "mini", target, canWrite: true, schemaVersion: "v1/create#0" },
      { id: "starts", owner: "core", subjectKind: "cli-manifest-catalog", subjectId: "all", canRead: true },
      { id: "outside", owner: "core", subjectKind: "approved-dependency-registry", subjectId: "all", canRead: true },
      { id: "elsewhere", owner: "core", subjectKind: "host-safeguard", subjectId: "x", canRead: true },
    ];
  }

  private values = (): Record<string, unknown> => ({
    waits: { source: "letterbox", created_at: hours(2).toISOString(), deadline: hours(-20).toISOString() },
    standing: { subject: "night-worker", operations: ["run.create"], targets: ["project:*"], state: "approved", max_run_budget_usd: 2, expires_at: hours(-90).toISOString() },
    sent: { logical_id: "mail", field: "value", status: "delivered" },
    starts: { declarations: [...Array(20).keys()].map((i) => ({ scenario: i ? `made-up-${i}` : "aquila", process_spawn_declared: true, declared_effect: i % 2 ? "read" : "destructive" })) },
    outside: { records: [...Array(30).keys()].map((i) => ({ ecosystem: "npm", package_name: i ? `package-${i}` : "clock-face", version_range: "^2.0.0", state: i % 5 ? "approved" : "approved_with_constraints", rationale: "Draws the hands of a clock", approved_by: "the builders" })) },
  });
}
