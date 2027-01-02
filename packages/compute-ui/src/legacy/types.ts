import type { ReactNode } from 'react';

export type MachineKind = 'local' | 'linked' | 'rental';

export interface MachineEntry {
  id: string;
  name: string;
  kind: MachineKind;
  status: string;
  tone?: 'ok' | 'warn' | 'muted';
  ownership?: string;
  detail?: string;
  platform?: string;
  meta?: string;
  os?: string;
  arch?: string;
  online?: boolean;
  heartbeat_fresh?: boolean;
  heartbeat_age_seconds?: number;
  dispatchable?: boolean;
  read_access?: boolean;
  grant_level?: 'none' | 'read' | 'operate' | 'full';
  grant?: string;
  scopes?: string[];
  readiness?: MachineReadinessFact[];
  revoked?: boolean;
}

export interface MachineReadinessFact {
  identity: string;
  passed: boolean;
  detail?: string;
  recovery_action?: string;
}

export interface MachineBridge {
  id: string;
  name: string;
  online: boolean;
  heartbeat_fresh: boolean;
  heartbeat_age_seconds?: number;
  dispatchable: boolean;
  status: string;
  read_access: boolean;
  grant_level?: 'none' | 'read' | 'operate' | 'full';
  grant?: string;
  scopes?: string[];
  readiness?: MachineReadinessFact[];
}

export interface ConnectPreset {
  name: string;
  description?: string;
  scopes: string[];
  grant_level?: 'none' | 'read' | 'operate' | 'full';
  elevated?: boolean;
  withholds?: string[];
}

export interface PairingRequestSummary {
  id: string;
  name: string;
  os?: string;
  arch?: string;
  endpoint?: string;
  confirmation_words: string[];
  key_fingerprint?: string;
  created_at?: string;
}

export interface PairingCode {
  code: string;
  control_plane_public_key: string;
  expires_at?: string;
  preset: string;
  scopes: string[];
}

export interface MachineConnectState {
  bridge_available: boolean;
  enrollment_available: boolean;
  error?: string;
  local?: MachineBridge;
  pending_requests: PairingRequestSummary[];
  presets: ConnectPreset[];
}

export interface GrantAccessResult {
  id: string;
  read_access: boolean;
  grant_level: string;
  grant: string;
  scopes: string[];
}

export interface MachineUpdateResult extends GrantAccessResult {
  name: string;
}

export interface MachineConnectClient {
  load(signal?: AbortSignal): Promise<MachineConnectState>;
  issuePairingCode(input: { name: string; preset: string }): Promise<PairingCode>;
  decideRequest(id: string, input: { approve: boolean; preset?: string; confirmation_words?: string[] }): Promise<{ node_id?: string; approved: boolean }>;
  grantAccess(id: string): Promise<GrantAccessResult>;
  rename(id: string, name: string): Promise<MachineUpdateResult>;
  applyPermissions(id: string, input: { preset: string; confirm?: boolean }): Promise<MachineUpdateResult>;
  forget(id: string, confirmName: string): Promise<{ id: string; removed: boolean }>;
}

export interface ProviderOffer {
  id: string;
  label: string;
  cpu?: string;
  memory?: string;
  vcpu_count?: number;
  memory_gb?: number;
  regions: string[];
}

export interface PriceFact {
  provider: string;
  offer_id: string;
  region: string;
  size: string;
  currency: string;
  server_minor_per_month: number;
  ipv4_minor_per_month: number;
  tax_basis: string;
  observed_at?: string;
  expires_at?: string;
  source_url?: string;
  source_version?: string;
}

export interface ProviderReadiness {
  current: string;
  credential_status?: string;
  purchase_enabled: boolean;
  prices: PriceFact[];
}

export interface ComputeProvider {
  id: string;
  name: string;
  console_url?: string;
  credential_label?: string;
  offers: ProviderOffer[];
  billing_facts?: Record<string, string>;
  readiness?: ProviderReadiness;
}

export interface ComputeCatalogue {
  providers: ComputeProvider[];
  provider_actions: boolean;
  reason?: string;
}

export interface ComputeSelection {
  provider: string;
  region: string;
  size: string;
  image: string;
  lifetime_seconds: number;
  idempotency_key: string;
}

export interface ComputeQuote {
  review_digest: string;
  provider: string;
  region: string;
  size: string;
  image: string;
  lifetime_seconds: number;
  currency: string;
  tax_basis: string;
  server_minor_per_month: number;
  ipv4_minor_per_month: number;
  total_minor_per_month: number;
  cap_monthly_minor: number;
  source_url?: string;
  source_version?: string;
  observed_at?: string;
  expires_at?: string;
  within_cap: boolean;
  offer_id?: string;
  purchase_ready: boolean;
  unavailable_reason?: string;
  payer_reference?: string;
}

export interface ComputeInstance {
  id: string;
  provider: string;
  provider_instance_id?: string;
  state: string;
  region?: string;
  size?: string;
  image?: string;
  address?: string;
  bridge_machine_id?: string;
  tenant?: string;
  display_name?: string;
  adoption_state?: string;
  adoption_evidence_status?: string;
  adoption_evidence_verified?: boolean;
  credential_step_ref?: string;
  spend_idempotency_key?: string;
  expires_at?: string;
  created_at?: string;
  running_at?: string;
  destroyed_at?: string;
  elapsed_cost: number;
  remaining_seconds: number;
  ssh_port?: number;
  ssh_user?: string;
}

export interface ComputeReleaseReceipt {
  idempotency_key: string;
  owner: string;
  instance_id: string;
  provider: string;
  provider_instance_id: string;
  action: string;
  state: string;
  reason?: string;
  created_at?: string;
  updated_at?: string;
}

export interface ComputeSpendReceipt {
  idempotency_key: string;
  provider: string;
  offer_id: string;
  region: string;
  size: string;
  currency: string;
  total_minor_per_month: number;
  tax_basis: string;
  quote_state: string;
  quote_reason?: string;
  cap_currency?: string;
  cap_monthly_minor: number;
  admission_decision: string;
  admission_reason?: string;
  request_state: string;
  instance_id?: string;
  created_at?: string;
  expires_at?: string;
  payer_reference?: string;
}

export interface ComputeRenewalReceipt {
  idempotency_key: string;
  owner: string;
  instance_id: string;
  provider: string;
  provider_instance_id: string;
  prior_expires_at?: string;
  requested_until?: string;
  spend_idempotency_key?: string;
  state: string;
  reason?: string;
  created_at?: string;
  updated_at?: string;
}

export interface ComputeInstanceDetail {
  instance: ComputeInstance;
  release_review?: string;
  release_receipt?: ComputeReleaseReceipt;
}

export interface ComputeClient {
  providers(signal?: AbortSignal): Promise<ComputeCatalogue>;
  preview(selection: ComputeSelection, signal?: AbortSignal): Promise<ComputeQuote>;
  request(selection: ComputeSelection & { review_digest: string }, signal?: AbortSignal): Promise<{ instance: ComputeInstance }>;
  instances(signal?: AbortSignal): Promise<ComputeInstance[]>;
  instance(id: string, signal?: AbortSignal): Promise<ComputeInstanceDetail>;
  release(id: string, input: { idempotency_key: string; release_review?: string }, signal?: AbortSignal): Promise<{ instance: ComputeInstance; receipt?: ComputeReleaseReceipt }>;
  spendReceipt(key: string, signal?: AbortSignal): Promise<ComputeSpendReceipt>;
  releaseReceipt(key: string, signal?: AbortSignal): Promise<{ receipt: ComputeReleaseReceipt; instance?: ComputeInstance }>;
  renewal?(id: string, input: { idempotency_key: string; requested_until: string }): Promise<{ receipt?: ComputeRenewalReceipt }>;
  renewalReceipt?(key: string): Promise<ComputeRenewalReceipt>;
  /** True only when the server can authorize an incremental extension for this owner. */
  renewalAvailable?: boolean;
  /** Optional inline notice source, e.g. "Sample data" or subscription requirement. */
  environmentLabel?: string;
}

export interface ScenarioLink {
  label: string;
  url: string;
}

export interface RentalDemand {
  cores: number;
  memoryGb: number;
  minutes?: number;
}

export type MachinesView = 'list' | 'link' | 'rent' | 'instance';

export interface MachinesDrawerProps {
  open: boolean;
  onClose: () => void;
  initialView?: MachinesView;
  initialInstanceId?: string;
  machines?: MachineEntry[];
  selectedMachineId?: string;
  onSelectMachine?: (id: string) => void;
  connect?: MachineConnectClient;
  pendingConnectRequests?: number;
  onLinkMachine?: () => void;
  compute?: ComputeClient;
  pendingOrderStorageKey?: string;
  rentalDemand?: RentalDemand;
  onCompareStart?: () => void;
  onInspectMachine?: (machineId: string) => void;
  externalLinks?: ScenarioLink[];
  bridgeLink?: ScenarioLink;
  onRefresh?: () => void;
  /** Optional custom content for a consumer-owned machine link flow. */
  linkContent?: ReactNode;
}
