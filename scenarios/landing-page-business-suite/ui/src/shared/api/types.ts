export type VariantAxes = Record<string, string>;

export interface VariantSpaceAxisVariant {
  id: string;
  label: string;
  description?: string;
  examples?: Record<string, string>;
  defaultWeight?: number;
  tags?: string[];
  status?: 'active' | 'experimental' | 'deprecated';
  agentHints?: string[];
}

export interface VariantSpaceAxis {
  _note?: string;
  variants: VariantSpaceAxisVariant[];
}

export interface VariantSpaceConstraints {
  _note?: string;
  disallowedCombinations?: Record<string, string>[];
}

export interface VariantSpace {
  _name: string;
  _schemaVersion: number;
  _note?: string;
  _agentGuidelines?: string[];
  axes: Record<string, VariantSpaceAxis>;
  constraints?: VariantSpaceConstraints;
}

export interface Variant {
  id?: number;
  slug: string;
  name: string;
  description?: string;
  weight?: number;
  status?: 'active' | 'archived' | 'deleted' | 'fallback';
  created_at?: string;
  updated_at?: string;
  archived_at?: string;
  axes?: VariantAxes;
  header_config?: LandingHeaderConfig;
}

export interface VariantSnapshotMeta {
	slug: string;
	name: string;
	description?: string;
	weight?: number;
	status?: 'active' | 'archived';
	axes: VariantAxes;
  header_config?: LandingHeaderConfig;
  seo_config?: Record<string, unknown>;
}

export interface VariantSnapshotMetadata {
  mode?: 'content-only' | 'full';
  updated_at?: string;
}

export interface VariantSnapshot {
  variant: VariantSnapshotMeta;
  sections: LandingSection[];
  _metadata?: VariantSnapshotMetadata;
}

export interface BundleProduct {
  id?: number;
  bundle_key: string;
  name: string;
  stripe_product_id: string;
  credits_per_usd: number;
  display_credits_multiplier: number;
  display_credits_label: string;
  environment?: string;
  metadata?: Record<string, unknown>;
}

export interface PlanDisplayMetadata {
  subtitle?: string;
  badge?: string;
  cta_label?: string;
  highlight?: boolean;
  features?: string[];
  [key: string]: unknown;
}

export interface AmountRange {
  min_cents: number;
  max_cents: number;
  step_cents: number;
  default_cents: number;
}

export interface PlanOption {
  plan_name: string;
  plan_tier: string;
  billing_interval: 'month' | 'year' | 'one_time';
  amount_cents: number;
  currency: string;
  intro_enabled: boolean;
  intro_type?: 'flat_amount' | 'percentage';
  intro_amount_cents?: number;
  intro_periods?: number;
  intro_price_lookup_key?: string;
  stripe_price_id: string;
  monthly_included_credits: number;
  one_time_bonus_credits: number;
  plan_rank?: number;
  bonus_type?: string;
  kind?: string;
  is_variable_amount?: boolean;
  /** Customer-chosen amount bounds; present only on variable-amount plans. */
  variable_amount?: AmountRange;
  display_enabled: boolean;
  bundle_key?: string;
  display_weight: number;
  metadata?: PlanDisplayMetadata;
}

export interface PricingOverview {
  bundle: BundleProduct;
  monthly: PlanOption[];
  yearly: PlanOption[];
  credit_topups?: PlanOption[];
  supporter_contributions?: PlanOption[];
  household_licenses?: PlanOption[];
  updated_at: string;
}

export interface CheckoutSession {
  session_id: string;
  session_kind?: string;
  status?: string;
  url: string;
  publishable_key?: string;
  customer_email?: string;
  stripe_price_id?: string;
  amount_cents?: number;
  currency?: string;
  success_url?: string;
  cancel_url?: string;
}

export interface BillingPortalResponse {
  url: string;
}

export interface DownloadAsset {
  id?: number;
  bundle_key: string;
  app_key: string;
  platform: string;
  artifact_url: string;
  artifact_source?: 'direct' | 'managed';
  artifact_id?: number;
  release_version: string;
  release_notes?: string;
  checksum?: string;
  requires_entitlement: boolean;
  metadata?: Record<string, unknown>;
  // Artifact metadata (populated when artifact_source is 'managed')
  artifact_filename?: string;
  artifact_size_bytes?: number;
  artifact_count?: number;
}

export interface DownloadStorageSettingsSnapshot {
  provider: 's3';
  bucket?: string;
  region?: string;
  endpoint?: string;
  force_path_style: boolean;
  default_prefix?: string;
  signed_url_ttl_seconds: number;
  public_base_url?: string;
  access_key_id_set: boolean;
  secret_access_key_set: boolean;
  session_token_set: boolean;
  credentials_from_authority: boolean;
  settings_row_available: boolean;
  access_key_id_state?: 'configured' | 'missing' | 'unavailable' | 'authority_error';
  secret_access_key_state?: 'configured' | 'missing' | 'unavailable' | 'authority_error';
  session_token_state?: 'configured' | 'missing' | 'unavailable' | 'authority_error';
  credentials_source?: string;
  credential_detail?: string;
  session_token_optional?: boolean;
}

export interface DownloadArtifact {
  id: number;
  bundle_key: string;
  provider: 's3';
  bucket: string;
  object_key: string;
  etag?: string;
  size_bytes?: number;
  sha256?: string;
  content_type?: string;
  original_filename?: string;
  platform?: string;
  release_version?: string;
  metadata?: Record<string, unknown>;
  created_at: string;
  updated_at: string;
  stable_object_uri?: string;
  app_key?: string;
  is_current?: boolean;
}

export interface DownloadStorefront {
  store: string;
  label: string;
  url: string;
  badge?: string;
}

/**
 * Operator-authored "signing pending / unsigned build" disclosure shown where a
 * download happens. Configured per app and per platform in the download
 * catalog metadata; the public projection validates and bounds the copy.
 */
export interface SigningNotice {
  title: string;
  body: string;
  severity: 'info' | 'warning';
  link_label?: string;
  link_url?: string;
}

export interface DownloadApp {
  bundle_key: string;
  app_key: string;
  name: string;
  tagline?: string;
  description?: string;
  icon_url?: string;
  screenshot_url?: string;
  install_overview?: string;
  install_steps?: string[];
  storefronts?: DownloadStorefront[];
  metadata?: Record<string, unknown>;
  display_order?: number;
  platforms: DownloadAsset[];
}

export type RemoteProfileStatus = 'unknown' | 'active' | 'expired' | 'error';

export interface RemoteProfile {
  id: number;
  tag: string;
  label?: string | null;
  api_base: string;
  connector_id?: string;
  remote_session_id?: string | null;
  status: RemoteProfileStatus;
  has_session: boolean;
  session_expires_at?: string;
  last_login_at?: string;
  last_used_at?: string;
  created_by?: number | null;
  created_at: string;
  updated_at: string;
}

export interface IncomingRemoteProfileSession {
  session_id: string;
  admin_email: string;
  connector_id: string;
  profile_tag?: string;
  origin?: string;
  created_at: string;
  last_activity: string;
  expires_at: string;
  ip_address?: string | null;
  user_agent?: string | null;
}

export interface RemoteProfileSessionLinks {
  profile_id: number;
  profile_tag: string;
  connector_id: string;
  local_has_session: boolean;
  local_status: string;
  local_session_expires_at?: string;
  remote_session_id?: string | null;
  remote_sessions?: IncomingRemoteProfileSession[];
}

export type SectionType =
  | 'hero'
  | 'features'
  | 'pricing'
  | 'cta'
  | 'testimonials'
  | 'faq'
  | 'footer'
  | 'video'
  | 'downloads';

export interface ContentSection {
  id: number;
  variant_id: number;
  /** Stable identifier within a JSON-backed variant snapshot. */
  key?: string;
  section_type: SectionType;
  content: Record<string, unknown>;
  order: number;
  enabled: boolean;
  created_at: string;
  updated_at: string;
}

export interface LandingSection {
  id?: number;
  /** Stable identifier within the selected variant snapshot. */
  key?: string;
  section_type: string;
  content: Record<string, unknown>;
  order: number;
  enabled?: boolean;
}

export type HeaderBrandingMode = 'none' | 'logo' | 'name' | 'logo_and_name';
export type HeaderNavLinkType = 'section' | 'downloads' | 'custom' | 'menu';
export type HeaderCTAMode = 'inherit_hero' | 'downloads' | 'custom' | 'hidden';

export interface LandingHeaderConfig {
  branding: HeaderBrandingConfig;
  nav: HeaderNavConfig;
  ctas: HeaderCTAGroup;
  behavior: HeaderBehaviorConfig;
}

export interface HeaderBrandingConfig {
  mode: HeaderBrandingMode;
  label?: string;
  subtitle?: string;
  mobile_preference?: 'auto' | 'logo' | 'name' | 'stacked';
  logo_url?: string | null;
  logo_icon_url?: string | null;
}

export interface HeaderNavConfig {
  links: LandingHeaderNavLink[];
}

export interface LandingHeaderNavLink {
  id: string;
  type: HeaderNavLinkType;
  label: string;
  section_type?: string;
  section_id?: number;
  anchor?: string;
  href?: string;
  visible_on?: HeaderVisibilityConfig;
  children?: LandingHeaderNavLink[];
}

export interface HeaderVisibilityConfig {
  desktop?: boolean;
  mobile?: boolean;
}

export interface HeaderCTAGroup {
  primary: HeaderCTAConfig;
  secondary: HeaderCTAConfig;
}

export interface HeaderCTAConfig {
  mode: HeaderCTAMode;
  label?: string;
  href?: string;
  variant?: 'solid' | 'ghost';
}

export interface HeaderBehaviorConfig {
  sticky: boolean;
  hide_on_scroll: boolean;
}

// Shared SEO branding inputs; not part of the public presentation response.
export interface LandingBranding {
  site_name: string;
  tagline?: string | null;
  logo_url?: string | null;
  logo_icon_url?: string | null;
  favicon_url?: string | null;
  theme_primary_color?: string | null;
  theme_background_color?: string | null;
  support_chat_url?: string | null;
  support_email?: string | null;
  coming_soon_enabled?: boolean | null;
  coming_soon_message?: string | null;
}

// Note: StripeCoupon type is exported from ./billing.ts via schema inference
// Re-export here for convenience in types-only imports
import type { StripeCoupon } from './schemas/billing.schema';
export type { StripeCoupon };

// Keep response validation and its type under one schema authority.
export type { LandingConfigResponse } from './schemas/landing.schema';

export interface MetricEvent {
  event_type: 'page_view' | 'scroll_depth' | 'click' | 'form_submit' | 'conversion' | 'download';
  variant_slug: string;
  session_id: string;
  visitor_id?: string;
  event_data?: Record<string, unknown>;
  event_id?: string;
  utm_source?: string;
  utm_medium?: string;
  utm_campaign?: string;
  utm_content?: string;
  landing_path?: string;
  referrer?: string;
  traffic_class?: 'human' | 'bot' | 'internal';
}

export interface AnalyticsSummary {
  total_visitors: number;
  total_downloads?: number;
  variant_stats: VariantStats[];
  top_cta?: string;
  top_cta_ctr?: number;
}

export interface VariantStats {
  variant_id: number;
  variant_slug: string;
  variant_name: string;
  views: number;
  cta_clicks: number;
  conversions: number;
  downloads: number;
  exposures?: number;
  conversion_rate: number;
  avg_scroll_depth?: number;
  trend?: 'up' | 'down' | 'stable';
}

export interface SubscriptionInfo {
  status: string;
  subscription_id?: string;
  customer_email?: string;
  plan_tier?: string;
  price_id?: string;
  bundle_key?: string;
  updated_at?: string;
}

export interface CreditInfo {
  customer_email: string;
  balance_credits: number;
  bonus_credits: number;
  display_credits_label: string;
  display_credits_multiplier: number;
}

export interface EntitlementPayload {
  billing_sources?: string[];
  status: string;
  plan_tier?: string;
  price_id?: string;
  features?: string[];
  app_access?: { app_key: string; bundle_key: string; status: string }[];
  household_licenses?: { app_key: string; bundle_key: string; status: string }[];
  credits?: CreditInfo;
  subscription?: SubscriptionInfo;
  billing_cycle_start?: number;
}

export interface BundleCatalogEntry {
  bundle: BundleProduct;
  prices: PlanOption[];
}

// Site-wide branding configuration
export interface SiteBranding {
  id: number;
  site_name: string;
  tagline?: string | null;
  logo_url?: string | null;
  logo_icon_url?: string | null;
  favicon_url?: string | null;
  apple_touch_icon_url?: string | null;
  default_title?: string | null;
  default_description?: string | null;
  default_og_image_url?: string | null;
  theme_primary_color?: string | null;
  theme_background_color?: string | null;
  canonical_base_url?: string | null;
  google_site_verification?: string | null;
  robots_txt?: string | null;
  support_chat_url?: string | null;
  support_email?: string | null;
  smtp_host?: string | null;
  smtp_port?: number | null;
  smtp_username?: string | null;
  smtp_password?: string | null;
  smtp_from?: string | null;
  coming_soon_enabled?: boolean | null;
  coming_soon_message?: string | null;
  created_at?: string;
  updated_at?: string;
  legal_name?: string | null;
  contact_address?: string | null;
  privacy_policy_markdown?: string | null;
  terms_markdown?: string | null;
  privacy_effective_date?: string | null;
  terms_effective_date?: string | null;
}

export interface SiteBrandingUpdate {
  site_name?: string;
  tagline?: string;
  logo_url?: string;
  logo_icon_url?: string;
  favicon_url?: string;
  apple_touch_icon_url?: string;
  default_title?: string;
  default_description?: string;
  default_og_image_url?: string;
  theme_primary_color?: string;
  theme_background_color?: string;
  canonical_base_url?: string;
  google_site_verification?: string;
  robots_txt?: string;
  support_chat_url?: string;
  support_email?: string;
  smtp_host?: string;
  smtp_port?: number;
  smtp_username?: string;
  smtp_password?: string;
  smtp_from?: string;
  coming_soon_enabled?: boolean;
  coming_soon_message?: string;
  legal_name?: string;
  contact_address?: string;
  privacy_policy_markdown?: string;
  terms_markdown?: string;
  privacy_effective_date?: string;
  terms_effective_date?: string;
}

export interface WaitlistEmail {
  id: number;
  email: string;
  source: string;
  created_at: string;
}

export interface PublicBranding {
  site_name: string;
  tagline?: string | null;
  logo_url?: string | null;
  logo_icon_url?: string | null;
  favicon_url?: string | null;
  theme_primary_color?: string | null;
  theme_background_color?: string | null;
  canonical_base_url?: string | null;
  support_chat_url?: string | null;
  coming_soon_enabled?: boolean | null;
  coming_soon_message?: string | null;
  support_email?: string | null;
  legal_name?: string | null;
  contact_address?: string | null;
  privacy_policy_markdown?: string | null;
  terms_markdown?: string | null;
  privacy_effective_date?: string | null;
  terms_effective_date?: string | null;
}

// Uploaded asset
export interface Asset {
  id: number;
  filename: string;
  original_filename: string;
  mime_type: string;
  size_bytes: number;
  storage_path: string;
  thumbnail_path?: string | null;
  alt_text?: string | null;
  category: string;
  uploaded_by?: string | null;
  created_at: string;
  url: string;
  derivatives?: Record<string, string>;
}

export type AssetCategory = 'logo' | 'favicon' | 'og_image' | 'general';

// Per-variant SEO configuration
export interface VariantSEOConfig {
  title?: string;
  description?: string;
  og_title?: string;
  og_description?: string;
  og_image_url?: string;
  twitter_card?: 'summary' | 'summary_large_image';
  canonical_path?: string;
  noindex?: boolean;
  structured_data?: Record<string, unknown>;
}

export interface VariantSEOResponse {
  site_name: string;
  title: string;
  description: string;
  og_title: string;
  og_description: string;
  og_image_url?: string;
  twitter_card?: string;
  canonical_url?: string;
  favicon_url?: string;
  apple_touch_icon_url?: string;
  theme_primary_color?: string;
  noindex: boolean;
  structured_data?: Record<string, unknown>;
}
