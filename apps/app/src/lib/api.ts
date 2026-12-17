// Self-hosted auth API client.
//
// Replaces the former Supabase client: tokens are issued by our own Go API
// (POST /api/auth/otp/request → /api/auth/otp/verify) and kept in
// localStorage. apiFetch() attaches the bearer token and transparently
// refreshes once on a 401.
//
// The API base URL comes from VITE_API_URL (build-time env); it defaults to
// the local Go server for development.

const RAW_BASE = import.meta.env.VITE_API_URL as string | undefined;

export const API_BASE =
  (RAW_BASE && RAW_BASE.replace(/\/+$/, "")) || "http://localhost:3000";

const ACCESS_TOKEN_KEY="lh.auth.at";
const REFRESH_TOKEN_KEY="lh.auth.rt";

// ── Types ────────────────────────────────────────────────────────────────────

export type OAuthProviderId = "google" | "facebook" | "apple" | "x";

export interface OAuthProviderInfo {
  id: OAuthProviderId;
  label: string;
  enabled: boolean;
  supports_email: boolean;
  available_capabilities: string[];
}

export interface ConnectedAccount {
  id: string;
  provider: OAuthProviderId | string;
  email?: string;
  email_verified: boolean;
  phone?: string;
  display_name?: string;
  username?: string;
  avatar_url?: string;
  can_login: boolean;
  scopes: string[];
  capabilities: string[];
  status: "active" | "needs_reauth" | "revoked" | string;
  created_at: string;
}

export interface LinkResult {
  link_code?: string;
  connection: ConnectedAccount;
  suggested_email?: string;
  suggested_email_verified?: boolean;
  suggested_phone?: string;
  email_limit_reached?: boolean;
  phone_limit_reached?: boolean;
}

export interface AuthUserContact {
  id: string;
  email?: string;
  phone?: string;
  is_primary?: boolean;
  is_verified?: boolean;
}

// Normalized user shape used by the frontend. `email` is derived from the
// primary entry of `emails` so consumers don't have to dig.
export type GenderOption = "male" | "female";

export interface AuthUser {
  id: string;
  email: string;
  phone?: string;
  auth_method?: string;
  session_email?: string;
  session_phone?: string;
  first_name?: string;
  last_name?: string;
  dob?: string;
  gender?: GenderOption | "";
  referral_code?: string;
  account_status?: "active" | "disabled" | "pending_deletion";
  disabled_at?: string | null;
  deletion_scheduled_for?: string | null;
  emails?: AuthUserContact[];
  phones?: AuthUserContact[];
  connections?: ConnectedAccount[];
}

export interface AuthConfig {
  phone_login_enabled: boolean;
}

export async function fetchAuthConfig(): Promise<AuthConfig> {
  try {
    const res = await fetch(`${API_BASE}/api/auth/config`);
    if (!res.ok) return { phone_login_enabled: true };
    const data = await res.json();
    return { phone_login_enabled: data.phone_login_enabled !== false };
  } catch {
    return { phone_login_enabled: true };
  }
}

export interface AuthSession {
  access_token: string;
  user: AuthUser;
}

export interface VerifyResult {
  access_token: string;
  refresh_token: string;
  user: Record<string, unknown>;
  household: unknown | null;
  is_new_user?: boolean;
}

// Raw user as returned by GET /api/auth/me, before normalization.
export interface RawUser {
  id?: string;
  first_name?: string;
  last_name?: string;
  dob?: string;
  gender?: GenderOption | "";
  referral_code?: string;
  account_status?: "active" | "disabled" | "pending_deletion";
  disabled_at?: string | null;
  deletion_scheduled_for?: string | null;
  emails?: AuthUserContact[];
  phones?: AuthUserContact[];
}

// Household shapes (GET /api/households/me), mirroring the Go models.
export interface HouseholdPlayerContact {
  id: string;
  player_id: string;
  first_name: string;
  last_name: string;
  dob?: string;
  gender?: GenderOption | "";
  relationship?: string;
  email?: string;
  phone?: string;
}

export interface HouseholdContact {
  id: string;
  household_id: string;
  first_name: string;
  last_name: string;
  dob?: string;
  gender?: GenderOption | "";
  email?: string;
  phone?: string;
  phone_verified?: boolean;
  receive_sms?: boolean;
  receive_email?: boolean;
  allow_recovery?: boolean;
  player_ids?: string[];
  created_at?: string;
  updated_at?: string;
}

export interface PlayerEmergencyContact {
  id: string;
  household_id: string;
  player_id: string;
  contact_type: "user" | "contact";
  contact_id: string;
  priority: number;
  created_at?: string;
  updated_at?: string;
}

export interface PersonRelationship {
  id: string;
  household_id: string;
  from_type: "user" | "player" | "contact";
  from_id: string;
  to_type: "user" | "player" | "contact";
  to_id: string;
  relationship: "parent_guardian" | "grandparent" | "aunt_uncle" | "sibling" | "other" | string;
  custom_label?: string;
  created_at?: string;
  updated_at?: string;
}

export interface HouseholdPlayer {
  id: string;
  first_name: string;
  last_name: string;
  dob?: string;
  gender?: GenderOption | "";
  email?: string;
  phone?: string;
  status?: string;
  graduation_year?: string;
  contacts?: HouseholdPlayerContact[];
  emergency_contacts?: PlayerEmergencyContact[];
}

export interface Household {
  id: string;
  owner_id?: string;
  created_at?: string;
  updated_at?: string;
  owner?: RawUser;
  players?: HouseholdPlayer[];
  contacts?: HouseholdContact[];
  relationships?: PersonRelationship[];
}

// ── Token storage ────────────────────────────────────────────────────────────

export function getAccessToken(): string | null {
  return localStorage.getItem(ACCESS_TOKEN_KEY);
}

export function getRefreshToken(): string | null {
  return localStorage.getItem(REFRESH_TOKEN_KEY);
}

export function saveTokens(accessToken: string, refreshToken: string): void {
  localStorage.setItem(ACCESS_TOKEN_KEY, accessToken);
  localStorage.setItem(REFRESH_TOKEN_KEY, refreshToken);
}

export function clearTokens(): void {
  localStorage.removeItem(ACCESS_TOKEN_KEY);
  localStorage.removeItem(REFRESH_TOKEN_KEY);
}

// ── Auth endpoints ───────────────────────────────────────────────────────────

// Requests a 6-digit login code for an email address or phone number.
export async function requestOtp(
  identifier: string,
): Promise<{ ok: boolean; channel?: "email" | "sms"; dev_sms_code?: string; error?: string }> {
  try {
    const res = await fetch(`${API_BASE}/api/auth/otp/request`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ identifier }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      return { ok: false, error: data.error || `Request failed (${res.status})` };
    }
    return {
      ok: true,
      channel: data.channel === "sms" ? "sms" : "email",
      dev_sms_code:
        typeof data.dev_sms_code === "string"
          ? data.dev_sms_code
          : typeof data.dev_email_code === "string"
            ? data.dev_email_code
            : undefined,
    };
  } catch {
    return { ok: false, error: "Network error. Please check your connection." };
  }
}

// Verifies an email or SMS OTP code and returns tokens + user profile.
export async function verifyOtp(
  identifier: string,
  code: string,
): Promise<{ ok: true; data: VerifyResult } | { ok: false; error: string }> {
  try {
    const res = await fetch(`${API_BASE}/api/auth/otp/verify`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ identifier, code }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      return { ok: false, error: data.error || `Verification failed (${res.status})` };
    }
    return { ok: true, data: data as VerifyResult };
  } catch {
    return { ok: false, error: "Network error. Please check your connection." };
  }
}

// Exchanges the stored refresh token for a fresh access token.
// Returns true on success. Clears stored tokens when the refresh token is
// invalid/revoked/expired; keeps them on pure network errors.
export async function refreshTokens(): Promise<boolean> {
  const refresh = getRefreshToken();
  if (!refresh) return false;
  try {
    const res = await fetch(`${API_BASE}/api/auth/refresh`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ refresh_token: refresh }),
    });
    if (!res.ok) {
      clearTokens();
      return false;
    }
    const data = await res.json();
    if (!data.access_token) {
      clearTokens();
      return false;
    }
    localStorage.setItem(ACCESS_TOKEN_KEY, data.access_token);
    return true;
  } catch {
    return false;
  }
}

// Revokes the stored refresh token server-side and clears local tokens.
export async function logoutUser(): Promise<void> {
  const refresh = getRefreshToken();
  clearTokens();
  if (!refresh) return;
  try {
    await fetch(`${API_BASE}/api/auth/logout`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ refresh_token: refresh }),
    });
  } catch {
    // Best effort — local tokens are already cleared.
  }
}

// ── OAuth & Connected Accounts ───────────────────────────────────────────────

export async function fetchOAuthProviders(): Promise<OAuthProviderInfo[]> {
  try {
    const res = await fetch(`${API_BASE}/api/auth/oauth/providers`);
    if (!res.ok) return [];
    const data = await res.json();
    return Array.isArray(data.providers) ? data.providers : [];
  } catch {
    return [];
  }
}

export function getOAuthLoginUrl(provider: string, redirectTo = "/dashboard"): string {
  const params = new URLSearchParams({ redirect_to: redirectTo });
  return `${API_BASE}/api/auth/oauth/${encodeURIComponent(provider)}/start?${params.toString()}`;
}

export function navigateExternal(url: string): void {
  window.location.assign(url);
}

export interface PendingOAuthInfo {
  token: string;
  provider: string;
  provider_label: string;
  display_name?: string;
  username?: string;
  email?: string;
  email_verified?: boolean;
  phone?: string;
  avatar_url?: string;
  matched_secondary_hint?: boolean;
}

const PENDING_OAUTH_STORAGE_KEY = "lh_pending_oauth";

export function savePendingOAuthLink(token: string, providerLabel: string): void {
  try {
    sessionStorage.setItem(PENDING_OAUTH_STORAGE_KEY, JSON.stringify({ token, providerLabel }));
  } catch {
    // ignore storage errors
  }
}

export function getPendingOAuthLink(): { token: string; providerLabel: string } | null {
  try {
    const raw = sessionStorage.getItem(PENDING_OAUTH_STORAGE_KEY);
    if (!raw) return null;
    const parsed = JSON.parse(raw);
    if (parsed && typeof parsed.token === "string" && parsed.token) {
      return {
        token: parsed.token,
        providerLabel: typeof parsed.providerLabel === "string" ? parsed.providerLabel : "social",
      };
    }
    return null;
  } catch {
    return null;
  }
}

export function clearPendingOAuthLink(): void {
  try {
    sessionStorage.removeItem(PENDING_OAUTH_STORAGE_KEY);
  } catch {
    // ignore storage errors
  }
}

export async function getPendingOAuth(
  token: string,
): Promise<{ ok: true; data: PendingOAuthInfo } | { ok: false; error: string }> {
  try {
    const res = await fetch(`${API_BASE}/api/auth/oauth/pending?token=${encodeURIComponent(token)}`);
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      return { ok: false, error: data.error || `Failed to load confirmation (${res.status})` };
    }
    return { ok: true, data: data as PendingOAuthInfo };
  } catch {
    return { ok: false, error: "Network error. Please check your connection." };
  }
}

export async function confirmPendingOAuthCreate(
  token: string,
): Promise<{ ok: true; data: VerifyResult } | { ok: false; error: string }> {
  try {
    const res = await fetch(`${API_BASE}/api/auth/oauth/pending/create`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ token }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      return { ok: false, error: data.error || `Account creation failed (${res.status})` };
    }
    return { ok: true, data: data as VerifyResult };
  } catch {
    return { ok: false, error: "Network error. Please check your connection." };
  }
}

export async function confirmPendingOAuthLink(
  token: string,
): Promise<{ ok: true; link_code?: string; provider?: string } | { ok: false; error: string }> {
  try {
    const res = await apiFetch("/api/auth/oauth/pending/link", {
      method: "POST",
      body: JSON.stringify({ token }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      return { ok: false, error: data.error || `Account linking failed (${res.status})` };
    }
    return { ok: true, link_code: data.link_code, provider: data.provider };
  } catch {
    return { ok: false, error: "Network error. Please check your connection." };
  }
}

export async function exchangeOAuthCode(
  code: string,
): Promise<{ ok: true; data: VerifyResult } | { ok: false; error: string }> {
  try {
    const res = await fetch(`${API_BASE}/api/auth/oauth/exchange`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ code }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      return { ok: false, error: data.error || `OAuth exchange failed (${res.status})` };
    }
    return { ok: true, data: data as VerifyResult };
  } catch {
    return { ok: false, error: "Network error. Please check your connection." };
  }
}

export async function fetchMyConnections(): Promise<ConnectedAccount[]> {
  const res = await apiFetch("/api/users/me/connections");
  if (!res.ok) return [];
  const data = await res.json().catch(() => []);
  return Array.isArray(data) ? data : [];
}

export async function startProviderConnection(
  provider: string,
  capabilities: string[] = ["sign_in"],
): Promise<{ ok: true; auth_url: string } | { ok: false; error: string }> {
  try {
    const res = await apiFetch(`/api/users/me/connections/${encodeURIComponent(provider)}/start`, {
      method: "POST",
      body: JSON.stringify({ capabilities, redirect_to: "/account" }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok || !data.auth_url) {
      return { ok: false, error: data.error || "Failed to start provider connection" };
    }
    return { ok: true, auth_url: data.auth_url as string };
  } catch {
    return { ok: false, error: "Network error while starting connection" };
  }
}

export async function fetchOAuthLinkResult(
  linkCode: string,
): Promise<{ ok: true; data: LinkResult } | { ok: false; error: string }> {
  try {
    const res = await apiFetch(`/api/users/me/connections/link-result?code=${encodeURIComponent(linkCode)}`);
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      return { ok: false, error: data.error || "Could not load link result" };
    }
    return { ok: true, data: data as LinkResult };
  } catch {
    return { ok: false, error: "Network error" };
  }
}

export async function dismissOAuthLinkResult(code?: string): Promise<void> {
  if (!code) return;
  try {
    await apiFetch("/api/users/me/connections/link-result/dismiss", {
      method: "POST",
      body: JSON.stringify({ code }),
    });
  } catch {
    // Best-effort cleanup; codes expire automatically after 5 minutes.
  }
}

export async function acceptConnectionContact(
  connectionId: string,
  payload: {
    add_email?: boolean;
    add_phone?: boolean;
    replace_email_id?: string;
    replace_phone_id?: string;
    link_code?: string;
  },
): Promise<{ ok: boolean; error?: string }> {
  try {
    const res = await apiFetch(`/api/users/me/connections/${encodeURIComponent(connectionId)}/accept-contact`, {
      method: "POST",
      body: JSON.stringify(payload),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      return { ok: false, error: data.error || "Failed to add secondary contact" };
    }
    return { ok: true };
  } catch {
    return { ok: false, error: "Network error" };
  }
}

export async function disconnectConnection(
  connectionId: string,
): Promise<{ ok: boolean; error?: string }> {
  try {
    const res = await apiFetch(`/api/users/me/connections/${encodeURIComponent(connectionId)}`, {
      method: "DELETE",
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      return { ok: false, error: data.error || "Failed to disconnect account" };
    }
    return { ok: true };
  } catch {
    return { ok: false, error: "Network error" };
  }
}

// ── Authenticated fetch ──────────────────────────────────────────────────────

// fetch() wrapper for API calls: prefixes API_BASE, attaches the bearer
// token, and on a 401 retries once after refreshing the access token.
export async function apiFetch(
  path: string,
  init: RequestInit = {},
  _retried = false,
): Promise<Response> {
  const headers = new Headers(init.headers);
  const token = getAccessToken();
  if (token) headers.set("Authorization", `Bearer ${token}`);
  if (init.body && !headers.has("Content-Type")) {
    headers.set("Content-Type", "application/json");
  }

  const res = await fetch(`${API_BASE}${path}`, { ...init, headers });

  if (res.status === 401 && !_retried && getRefreshToken()) {
    const refreshed = await refreshTokens();
    if (refreshed) {
      return apiFetch(path, init, true);
    }
  }
  return res;
}

// ── Account Recovery (Tier 1, Tier 2, Tier 3 & Completion) ────────────────────

export interface RecoveryCodesStatus {
  remaining_count: number;
  total_count: number;
  generated_at?: string | null;
}

export interface RecoveryOption {
  channel_type: "user_email" | "user_phone" | "household_contact_email" | "household_contact_phone";
  channel_id: string;
  channel: "email" | "sms";
  masked_target: string;
  label: string;
}

export async function fetchRecoveryCodesStatus(): Promise<RecoveryCodesStatus> {
  const res = await apiFetch("/api/users/me/recovery-codes");
  if (!res.ok) return { remaining_count: 0, total_count: 0, generated_at: null };
  return res.json();
}

export async function regenerateRecoveryCodes(): Promise<
  | { ok: true; codes: string[]; total_count: number; remaining_count: number; generated_at: string }
  | { ok: false; error: string }
> {
  try {
    const res = await apiFetch("/api/users/me/recovery-codes/regenerate", { method: "POST" });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      return { ok: false, error: data.error || "Failed to generate recovery codes" };
    }
    return {
      ok: true,
      codes: Array.isArray(data.codes) ? data.codes : [],
      total_count: data.total_count ?? 8,
      remaining_count: data.remaining_count ?? 8,
      generated_at: data.generated_at,
    };
  } catch {
    return { ok: false, error: "Network error. Please try again." };
  }
}

export async function lookupRecoveryOptions(
  identifier: string,
): Promise<{ ok: true; options: RecoveryOption[]; message: string } | { ok: false; error: string }> {
  try {
    const res = await fetch(`${API_BASE}/api/auth/recovery/backup/options`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ identifier }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      return { ok: false, error: data.error || "Lookup failed" };
    }
    return {
      ok: true,
      options: Array.isArray(data.options) ? data.options : [],
      message: data.message || "",
    };
  } catch {
    return { ok: false, error: "Network error. Please check your connection." };
  }
}

export async function startBackupRecovery(payload: {
  identifier: string;
  channel_type: string;
  channel_id: string;
}): Promise<{ ok: true; challenge_id: string; channel: "email" | "sms"; dev_sms_code?: string } | { ok: false; error: string }> {
  try {
    const res = await fetch(`${API_BASE}/api/auth/recovery/backup/start`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      return { ok: false, error: data.error || "Could not send recovery code" };
    }
    return { ok: true, challenge_id: data.challenge_id, channel: data.channel, dev_sms_code: data.dev_sms_code };
  } catch {
    return { ok: false, error: "Network error. Please check your connection." };
  }
}

export async function verifyBackupRecovery(payload: {
  challenge_id: string;
  code: string;
  owner_dob: string;
}): Promise<{ ok: true; data: VerifyResult } | { ok: false; error: string }> {
  try {
    const res = await fetch(`${API_BASE}/api/auth/recovery/backup/verify`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      return { ok: false, error: data.error || "Verification failed" };
    }
    return { ok: true, data: data as VerifyResult };
  } catch {
    return { ok: false, error: "Network error. Please check your connection." };
  }
}

export async function verifyRecoveryCode(payload: {
  identifier: string;
  recovery_code: string;
}): Promise<{ ok: true; data: VerifyResult } | { ok: false; error: string }> {
  try {
    const res = await fetch(`${API_BASE}/api/auth/recovery/code/verify`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      return { ok: false, error: data.error || "Invalid recovery code" };
    }
    return { ok: true, data: data as VerifyResult };
  } catch {
    return { ok: false, error: "Network error. Please check your connection." };
  }
}

export async function submitRecoveryRequest(payload: {
  claimed_name: string;
  old_identifier: string;
  new_email: string;
  contact_phone?: string;
  owner_dob_claim?: string;
  dependent_details?: string;
  notes?: string;
}): Promise<{ ok: true; ticket_id: string; message: string } | { ok: false; error: string }> {
  try {
    const res = await fetch(`${API_BASE}/api/auth/recovery/request`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(payload),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      return { ok: false, error: data.error || "Failed to submit recovery request" };
    }
    return { ok: true, ticket_id: data.ticket_id, message: data.message };
  } catch {
    return { ok: false, error: "Network error. Please check your connection." };
  }
}

export async function redeemRecoveryToken(
  token: string,
): Promise<{ ok: true; data: VerifyResult } | { ok: false; error: string }> {
  try {
    const res = await fetch(`${API_BASE}/api/auth/recovery/token/redeem`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ token }),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      return { ok: false, error: data.error || "Invalid or expired recovery link" };
    }
    return { ok: true, data: data as VerifyResult };
  } catch {
    return { ok: false, error: "Network error. Please check your connection." };
  }
}

export async function completeAccountRecovery(payload: {
  promote_email_id?: string;
  revoke_connection_ids?: string[];
}): Promise<{ ok: true; data: VerifyResult } | { ok: false; error: string }> {
  try {
    const res = await apiFetch("/api/users/me/recovery/complete", {
      method: "POST",
      body: JSON.stringify(payload),
    });
    const data = await res.json().catch(() => ({}));
    if (!res.ok) {
      return { ok: false, error: data.error || "Failed to finalize recovery" };
    }
    return { ok: true, data: data as VerifyResult };
  } catch {
    return { ok: false, error: "Network error. Please check your connection." };
  }
}

// ── Unified Notification Center & Account Recommendations ────────────────────

export interface NotificationCenterItem {
  id: string;
  category: string;
  category_label: string;
  priority: "high" | "medium" | "low";
  title: string;
  summary: string;
  why: string;
  action_label: string;
  action_href: string;
  tab_id?: string;
  setting_id?: string;
  channels_delivered?: string;
  dismissible: boolean;
  read: boolean;
  dismissed: boolean;
  created_at?: string;
}

export interface NotificationEventRecord {
  id: string;
  user_id: string;
  category: "security" | "billing" | "account";
  priority: "high" | "medium" | "low";
  title: string;
  summary: string;
  action_label?: string;
  action_href?: string;
  channels_delivered: string;
  read_at?: string | null;
  dismissed_at?: string | null;
  created_at: string;
}

export interface PaginatedResponse<T> {
  items: T[];
  page: number;
  page_size: number;
  total: number;
  total_pages: number;
  has_more: boolean;
}

export async function fetchNotificationEvents(): Promise<NotificationEventRecord[]> {
  const res = await apiFetch("/api/users/me/notifications/events");
  if (!res.ok) return [];
  return res.json();
}

export async function fetchNotificationEventsPage(opts: {
  page?: number;
  pageSize?: number;
  category?: string;
} = {}): Promise<PaginatedResponse<NotificationEventRecord>> {
  const params = new URLSearchParams();
  params.set("paginated", "true");
  params.set("page", String(opts.page ?? 1));
  params.set("page_size", String(opts.pageSize ?? 8));
  if (opts.category && opts.category !== "all") {
    params.set("category", opts.category);
  }
  const res = await apiFetch(`/api/users/me/notifications/events?${params.toString()}`);
  if (!res.ok) {
    return { items: [], page: 1, page_size: opts.pageSize ?? 8, total: 0, total_pages: 1, has_more: false };
  }
  return res.json();
}

// ── Account Lifecycle (Disable / Deletion Cooldown) ──────────────────────────

export interface AccountLifecycleResponse {
  ok: boolean;
  account_status?: "active" | "disabled" | "pending_deletion";
  disabled_at?: string;
  deletion_requested_at?: string;
  deletion_scheduled_for?: string;
  cooldown_days?: number;
  error?: string;
}

async function postLifecycleAction(path: string, body?: unknown): Promise<AccountLifecycleResponse> {
  const res = await apiFetch(path, {
    method: "POST",
    body: body ? JSON.stringify(body) : undefined,
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    return { ok: false, error: data.error || "Request failed" };
  }
  return { ok: true, ...data };
}

export function disableMyAccount(confirmation: string): Promise<AccountLifecycleResponse> {
  return postLifecycleAction("/api/users/me/disable", { confirmation });
}

export function reactivateMyAccount(): Promise<AccountLifecycleResponse> {
  return postLifecycleAction("/api/users/me/reactivate");
}

export function scheduleAccountDeletion(confirmation: string): Promise<AccountLifecycleResponse> {
  return postLifecycleAction("/api/users/me/delete", { confirmation });
}

export function cancelAccountDeletion(): Promise<AccountLifecycleResponse> {
  return postLifecycleAction("/api/users/me/delete/cancel");
}

// ── Sessions & Login Activity ────────────────────────────────────────────────

export interface SessionActivityItem {
  id: string;
  auth_method: string;
  provider: string;
  session_email?: string;
  session_phone?: string;
  ip_address?: string;
  device_label?: string;
  location?: string;
  status: "active" | "revoked" | "expired";
  is_current: boolean;
  last_used_at?: string;
  created_at: string;
  expires_at: string;
}

export interface MySessionsResponse {
  current_session: {
    session_id?: string;
    auth_method: string;
    provider: string;
    session_email?: string;
    session_phone?: string;
  };
  sessions: SessionActivityItem[];
  page: number;
  page_size: number;
  total: number;
  total_pages: number;
  has_more: boolean;
  other_active_count: number;
}

export async function fetchMySessions(page = 1, pageSize = 5): Promise<MySessionsResponse> {
  const params = new URLSearchParams({
    page: String(page),
    page_size: String(pageSize),
  });
  const res = await apiFetch(`/api/users/me/sessions?${params.toString()}`);
  if (!res.ok) {
    return {
      current_session: { auth_method: "", provider: "" },
      sessions: [],
      page: 1,
      page_size: pageSize,
      total: 0,
      total_pages: 1,
      has_more: false,
      other_active_count: 0,
    };
  }
  return res.json();
}

export async function revokeSession(id: string): Promise<boolean> {
  const res = await apiFetch(`/api/users/me/sessions/${encodeURIComponent(id)}`, {
    method: "DELETE",
  });
  return res.ok;
}

export async function revokeOtherSessions(): Promise<boolean> {
  const res = await apiFetch("/api/users/me/sessions/revoke-others", {
    method: "POST",
  });
  return res.ok;
}

export async function exportMyDataPDF(): Promise<{ ok: true; blob: Blob } | { ok: false; error: string }> {
  try {
    const res = await apiFetch("/api/users/me/export/pdf");
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      return { ok: false, error: data.error || "Failed to export account data." };
    }
    const blob = await res.blob();
    return { ok: true, blob };
  } catch {
    return { ok: false, error: "Network error while exporting your data." };
  }
}

// Opens a new tab synchronously on user interaction before fetching so browsers
// never block it as a popup, then populates the tab with the PDF Blob URL.
export async function openAccountDataPDF(): Promise<{ ok: true; blobUrl: string } | { ok: false; error: string }> {
  const previewTab = window.open("", "_blank");
  const res = await exportMyDataPDF();
  if (!res.ok) {
    previewTab?.close();
    return res;
  }
  const blobUrl = URL.createObjectURL(res.blob);
  if (previewTab && !previewTab.closed) {
    previewTab.location.href = blobUrl;
  } else {
    const link = document.createElement("a");
    link.href = blobUrl;
    link.target = "_blank";
    link.rel = "noopener noreferrer";
    link.download = "limitless-hoops-account-data.pdf";
    link.click();
  }
  return { ok: true, blobUrl };
}

export interface NotificationCenterResponse {
  items: NotificationCenterItem[];
  unread_count: number;
  account_recommendations_count: number;
  dismissed_count: number;
  has_more?: boolean;
}

export async function fetchNotificationCenter(includeDismissed = false, limit = 20): Promise<NotificationCenterResponse> {
  const params = new URLSearchParams();
  if (includeDismissed) params.set("include_dismissed", "true");
  params.set("limit", String(limit));
  const res = await apiFetch(`/api/users/me/notifications/center?${params.toString()}`);
  if (!res.ok) {
    return {
      items: [],
      unread_count: 0,
      account_recommendations_count: 0,
      dismissed_count: 0,
      has_more: false,
    };
  }
  return res.json();
}

export async function markNotificationCenterRead(id: string): Promise<void> {
  await apiFetch(`/api/users/me/notifications/center/${encodeURIComponent(id)}/read`, {
    method: "POST",
  });
}

export async function markAllNotificationCenterRead(): Promise<void> {
  await apiFetch("/api/users/me/notifications/center/read-all", {
    method: "POST",
  });
}

export async function dismissNotificationCenterItem(id: string): Promise<boolean> {
  const res = await apiFetch(`/api/users/me/notifications/center/${encodeURIComponent(id)}/dismiss`, {
    method: "POST",
  });
  return res.ok;
}

export async function restoreNotificationCenterItems(): Promise<void> {
  await apiFetch("/api/users/me/notifications/center/restore", {
    method: "POST",
  });
}