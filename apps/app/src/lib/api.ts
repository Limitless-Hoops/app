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

export interface AuthUserContact {
  id: string;
  email?: string;
  phone?: string;
  is_primary?: boolean;
  is_verified?: boolean;
}

// Normalized user shape used by the frontend. `email` is derived from the
// primary entry of `emails` so consumers don't have to dig.
export interface AuthUser {
  id: string;
  email: string;
  first_name?: string;
  last_name?: string;
  dob?: string;
  emails?: AuthUserContact[];
  phones?: AuthUserContact[];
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
}

// Raw user as returned by GET /api/auth/me, before normalization.
export interface RawUser {
  id?: string;
  first_name?: string;
  last_name?: string;
  dob?: string;
  emails?: AuthUserContact[];
  phones?: AuthUserContact[];
}

// Household shapes (GET /api/households/me), mirroring the Go models.
export interface HouseholdPlayerContact {
  id: string;
  player_id: string;
  first_name: string;
  last_name: string;
  relationship?: string;
  email?: string;
  phone?: string;
}

export interface HouseholdPlayer {
  id: string;
  first_name: string;
  last_name: string;
  dob?: string;
  email?: string;
  phone?: string;
  status?: string;
  graduation_year?: string;
  contacts?: HouseholdPlayerContact[];
}

export interface Household {
  id: string;
  owner_id?: string;
  created_at?: string;
  updated_at?: string;
  owner?: RawUser;
  players?: HouseholdPlayer[];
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

// Requests a 6-digit login code. Always succeeds server-side for syntactically
// valid emails (to avoid leaking which accounts exist); errors here are
// network/parse failures only.
export async function requestOtp(
  email: string,
): Promise<{ ok: boolean; error?: string }> {
  try {
    const res = await fetch(`${API_BASE}/api/auth/otp/request`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ email }),
    });
    if (!res.ok) {
      const data = await res.json().catch(() => ({}));
      return { ok: false, error: data.error || `Request failed (${res.status})` };
    }
    return { ok: true };
  } catch {
    return { ok: false, error: "Network error. Please check your connection." };
  }
}

// Verifies a code and returns the access + refresh tokens and user profile.
export async function verifyOtp(
  email: string,
  code: string,
): Promise<{ ok: true; data: VerifyResult } | { ok: false; error: string }> {
  try {
    const res = await fetch(`${API_BASE}/api/auth/otp/verify`, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ email, code }),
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