import { request } from "./client";

export type AuthPolicy = { max_attempts: number; attempt_limit: number; settle: number };
export type AuthProfile = {
  id: string;
  device_id: string;
  method: string;
  credential_identity: string;
  credential_field: string;
  verification: string;
  policy: AuthPolicy;
  status: string;
  last_outcome?: string;
  revoked_at?: string;
  created_at: string;
  updated_at: string;
};
export type ProviderStatus = { provider?: string; provider_state: string; configured: boolean; provider_detail?: string };

export const listAuthProfiles = () => request<{ profiles: AuthProfile[] }>("/api/v1/auth/profiles");
export const getAuthProfile = (id: string) => request<{ profile: AuthProfile; provider: ProviderStatus }>(`/api/v1/auth/profiles/${encodeURIComponent(id)}`);
