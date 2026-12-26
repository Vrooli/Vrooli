// Cross-scenario reach and configuration ownership is documented in the
// repository's docs/concepts/REACH-AND-CONFIGURATION.md. Historical machine-linking
// proposals are recoverable through docs/PROGRESS.md.
import { createClient } from "@connectrpc/connect";
import { create } from "@bufbuild/protobuf";
import {
  MachineService,
  FleetState,
} from "@vrooli/proto-types/web-console/v1/machines/machines_pb";
import type {
  Machine as MachineMessage,
  JoinRequest as JoinRequestMessage,
  PermissionPreset as PresetMessage,
} from "@vrooli/proto-types/web-console/v1/machines/machines_pb";
import { AnswerSchema } from "@vrooli/proto-types/vrooli-onboarding/v1/operatorinputs/operatorinputs_pb";
import type { Answer } from "@vrooli/proto-types/vrooli-onboarding/v1/operatorinputs/operatorinputs_pb";
import type { GetReadinessResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/readiness/readiness_pb";
import type { GetApplyRunResponse, StartApplyResponse } from "@vrooli/proto-types/vrooli-onboarding/v1/apply/apply_pb";
import type { GetMachineResponse } from "@vrooli/proto-types/vrooli-bridge/v1/machines/machines_pb";
import { OperatorInputKind, type OperatorInputRequest } from "@vrooli/proto-types/setup/v1/operator_input_pb";
import { AnswerSecretRequestSchema, CreateGrantRequestSchema, RevokeGrantRequestSchema, type CredentialGrant, type ListGrantsResponse } from "@vrooli/proto-types/vrooli-bridge/v1/credentialgrant/credentialgrant_pb";

import { transport } from "./client";
import { decodeTarget, type TerminalTarget } from "./targets";

export const machineClient = createClient(MachineService, transport);

export interface ConfigurationQuestion {
  id: string;
  kind: "secret" | "choice" | "confirm" | "path" | "enum" | "boolean" | "duration" | "confirmation";
  title: string;
  description?: string;
  default?: string;
  options?: string[];
  required: boolean;
  validation?: string;
  owner?: string;
  input_id?: string;
  candidates?: Array<{
    id: string;
    label: string;
    status?: string;
    risk?: string;
    remediation?: string;
  }>;
}

export type MachineConfigurationDetail = GetMachineResponse;

export async function getConfiguration(machineId: string): Promise<{ targetId: string; questions: ConfigurationQuestion[]; readiness: GetReadinessResponse | null; detail: MachineConfigurationDetail | null }> {
  const response = await machineClient.getConfiguration({ machineId });
  const detail = response.machineDetail ?? null;
  return { targetId: response.targetId, questions: (response.questions?.requests ?? []).map(questionToConfigurationQuestion), readiness: response.readiness ?? null, detail };
}

export async function resolveConfiguration(machineId: string, answers: Array<{ request_id: string; value: string }>, expectedRevision = ""): Promise<{ targetId: string; result: unknown }> {
  const typedAnswers: Answer[] = answers.map((answer) => create(AnswerSchema, { requestId: answer.request_id, value: answer.value }));
  const request: { machineId: string; expectedRevision?: string; answers: Answer[] } = { machineId, answers: typedAnswers };
  if (expectedRevision.trim() !== "") request.expectedRevision = expectedRevision.trim();
  const response = await machineClient.resolveConfiguration(request);
  return { targetId: response.targetId, result: response.result ?? null };
}

function questionToConfigurationQuestion(question: OperatorInputRequest): ConfigurationQuestion {
  return {
    id: question.id,
    kind: inputKindName(question.kind),
    title: question.title,
    description: question.description,
    default: question.defaultValue,
    options: question.options,
    required: question.required,
    validation: question.validation,
    owner: question.owner,
    input_id: question.inputId,
    candidates: question.candidates.map((candidate) => ({ id: candidate.id, label: candidate.label, status: candidate.status, risk: candidate.risk, remediation: candidate.remediation })),
  };
}

function inputKindName(kind: OperatorInputKind): ConfigurationQuestion["kind"] {
  switch (kind) {
    case OperatorInputKind.SECRET: return "secret";
    case OperatorInputKind.CHOICE: return "choice";
    case OperatorInputKind.CONFIRM: return "confirm";
    case OperatorInputKind.PATH: return "path";
    case OperatorInputKind.ENUM: return "enum";
    case OperatorInputKind.BOOLEAN: return "boolean";
    case OperatorInputKind.DURATION: return "duration";
    case OperatorInputKind.CONFIRMATION: return "confirmation";
    default: return "choice";
  }
}

export function listCredentialGrants(machineId: string): Promise<ListGrantsResponse> {
  return machineClient.listCredentialGrants({ machineId });
}

export function createCredentialGrant(request: { nodeId: string; logicalId: string; field: string; class: string; retention: string }): Promise<CredentialGrant> {
  return machineClient.createCredentialGrant(create(CreateGrantRequestSchema, { nodeId: request.nodeId, logicalId: request.logicalId, field: request.field, class: request.class, retention: request.retention, generation: 1n }));
}

export function revokeCredentialGrant(id: string): Promise<CredentialGrant> {
  return machineClient.revokeCredentialGrant(create(RevokeGrantRequestSchema, { id }));
}

export function answerSecret(request: { nodeId: string; logicalId: string; field: string; value: string }): Promise<CredentialGrant> {
  return machineClient.answerSecret(create(AnswerSecretRequestSchema, { nodeId: request.nodeId, logicalId: request.logicalId, field: request.field, value: request.value, class: "user_prompt", retention: "durable" }));
}

export async function reapplyConfiguration(machineId: string): Promise<{ targetId: string; result?: StartApplyResponse }> {
  const response = await machineClient.reapplyConfiguration({ machineId });
  return { targetId: response.targetId, result: response.result };
}

export async function getConfigurationApplyStatus(machineId: string, runId: string): Promise<GetApplyRunResponse> {
  const response = await machineClient.getConfigurationApplyStatus({ machineId, runId });
  return response;
}

export type FleetStatus = "ready" | "empty" | "unenrolled" | "unreachable";

/** The effect families a grant confers, least to most consequential. */
export type GrantEffect = "read" | "write" | "destructive";

export interface Grant {
  /** The grant as a sentence. Nobody should read a scope string to understand it. */
  summary: string;
  effects: GrantEffect[];
  /** How many apps the grant names. Meaningless when coversAllApps is true. */
  appCount: number;
  coversAllApps: boolean;
  /** The concrete scopes, kept for audit rather than for the primary reading. */
  scopes: string[];
  /** The preset this grant exactly matches, or "" when it was customized. */
  preset: string;
}

export interface Machine {
  target: TerminalTarget;
  grant: Grant;
  drift?: MachineDrift[];
  /** Seconds since the control plane last heard from this machine. */
  heartbeatAgeSeconds: number;
  /** False for the computer the console runs on. */
  manageable: boolean;
}

export interface MachineDrift {
  kind: string;
  name: string;
  reason: string;
}

export interface JoinRequest {
  id: string;
  name: string;
  os: string;
  arch: string;
  endpoint: string;
  /** Derived from both machines' keys — the one field the sender cannot choose. */
  confirmationWords: string[];
  keyFingerprint: string;
  requestedAgeSeconds: number;
}

export interface PermissionPreset {
  name: string;
  title: string;
  description: string;
  scopes: string[];
  withholds: string[];
  summary: string;
  effects: GrantEffect[];
  appCount: number;
}

export interface ControlPlane {
  reachable: boolean;
  /**
   * The API base the server dials. Identity and diagnostics only — never an
   * href. It is resolved server-side against loopback and the API port, so a
   * browser that opens it reaches a Connect endpoint, or the wrong computer.
   */
  endpoint: string;
  detail: string;
  /**
   * The control plane's interface, resolved by the server against this
   * browser's own origin. Empty when it could not be located, in which case
   * call sites hide the affordance rather than render a dead link.
   */
  consoleUrl: string;
}

export interface Fleet {
  status: FleetStatus;
  machines: Machine[];
  joinRequests: JoinRequest[];
  presets: PermissionPreset[];
  message: string;
  recoveryAction: string;
  controlPlane: ControlPlane;
}

export interface IssuedCode {
  code: string;
  expiresAt: number;
}

function fleetStatus(state: FleetState): FleetStatus {
  switch (state) {
    case FleetState.EMPTY:
      return "empty";
    case FleetState.UNENROLLED:
      return "unenrolled";
    case FleetState.UNREACHABLE:
      return "unreachable";
    default:
      return "ready";
  }
}

function effects(values: string[]): GrantEffect[] {
  const allowed: GrantEffect[] = ["read", "write", "destructive"];
  return allowed.filter((effect) => values.includes(effect));
}

function decodeGrant(grant: MachineMessage["grant"]): Grant {
  return {
    summary: grant?.summary ?? "",
    effects: effects(grant?.effects ?? []),
    appCount: grant?.appCount ?? 0,
    coversAllApps: grant?.coversAllApps ?? false,
    scopes: grant?.scopes ?? [],
    preset: grant?.preset ?? "",
  };
}

export function decodeMachine(machine: MachineMessage): Machine {
  return {
    target: machine.target ? decodeTarget(machine.target) : { id: "", kind: "bridge-node", label: "", available: false },
    grant: decodeGrant(machine.grant),
    drift: (machine.drift ?? []).map((item) => ({ kind: item.kind, name: item.name, reason: item.reason })),
    heartbeatAgeSeconds: Number(machine.heartbeatAgeSeconds),
    manageable: machine.manageable,
  };
}

function decodeJoinRequest(request: JoinRequestMessage): JoinRequest {
  return {
    id: request.id,
    name: request.name,
    os: request.os,
    arch: request.arch,
    endpoint: request.endpoint,
    confirmationWords: request.confirmationWords,
    keyFingerprint: request.keyFingerprint,
    requestedAgeSeconds: Number(request.requestedAgeSeconds),
  };
}

function decodePreset(preset: PresetMessage): PermissionPreset {
  return {
    name: preset.name,
    title: preset.title || preset.name,
    description: preset.description,
    scopes: preset.scopes,
    withholds: preset.withholds,
    summary: preset.summary,
    effects: effects(preset.effects),
    appCount: preset.appCount,
  };
}

export async function listFleet(): Promise<Fleet> {
  const response = await machineClient.list({});
  return {
    status: fleetStatus(response.state),
    machines: response.machines.map(decodeMachine),
    joinRequests: response.joinRequests.map(decodeJoinRequest),
    presets: response.presets.map(decodePreset),
    message: response.message,
    recoveryAction: response.recoveryAction,
    controlPlane: {
      reachable: response.controlPlane?.reachable ?? false,
      endpoint: response.controlPlane?.endpoint ?? "",
      detail: response.controlPlane?.detail ?? "",
      consoleUrl: response.controlPlane?.consoleUrl ?? "",
    },
  };
}

export async function issueJoinCode(label = ""): Promise<IssuedCode> {
  const response = await machineClient.issueCode({ label });
  return { code: response.code, expiresAt: Date.now() + Number(response.expiresInSeconds) * 1000 };
}

export interface DecideInput {
  requestId: string;
  approve: boolean;
  confirmationWords: string[];
  preset: string;
}

export async function decideJoinRequest(input: DecideInput): Promise<string> {
  const response = await machineClient.decide(input);
  return response.message;
}

export async function setMachineGrant(machineId: string, preset: string): Promise<Machine | null> {
  const response = await machineClient.setGrant({ machineId, preset });
  return response.machine ? decodeMachine(response.machine) : null;
}

export async function forgetMachine(machineId: string): Promise<void> {
  await machineClient.forget({ machineId });
}
