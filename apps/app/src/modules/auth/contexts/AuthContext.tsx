import { useEffect, useState, useCallback } from "react";
import type { ReactNode } from "react";
import {
  apiFetch,
  clearTokens,
  getAccessToken,
  logoutUser,
} from "@/lib/api";
import type {
  AuthSession,
  AuthUser,
  AuthUserContact,
  ConnectedAccount,
  Household,
  RawUser,
} from "@/lib/api";
import { AuthContext } from "./auth-context";

// Normalizes the raw user object from GET /api/auth/me into the frontend's
// AuthUser shape (deriving primary `email` and `phone` top-level fields).
function normalizeUser(
  raw: RawUser,
  connections: ConnectedAccount[] = [],
  authMethod?: string,
  sessionEmail?: string,
  sessionPhone?: string,
): AuthUser {
  const emails: AuthUserContact[] = raw?.emails ?? [];
  const phones: AuthUserContact[] = raw?.phones ?? [];
  const primaryEmail =
    emails.find((e) => e.is_primary)?.email ?? emails[0]?.email ?? "";
  const primaryPhone =
    phones.find((p) => p.is_primary)?.phone ?? phones[0]?.phone ?? "";
  return {
    id: raw?.id ?? "",
    email: primaryEmail,
    phone: primaryPhone,
    auth_method: authMethod,
    session_email: sessionEmail || primaryEmail,
    session_phone: sessionPhone || primaryPhone,
    first_name: raw?.first_name,
    last_name: raw?.last_name,
    dob: raw?.dob,
    gender: raw?.gender,
    referral_code: raw?.referral_code,
    account_status: raw?.account_status ?? "active",
    disabled_at: raw?.disabled_at ?? null,
    deletion_scheduled_for: raw?.deletion_scheduled_for ?? null,
    emails,
    phones,
    connections,
  };
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [session, setSession] = useState<AuthSession | null>(null);
  const [household, setHousehold] = useState<Household | null>(null);
  const [loading, setLoading] = useState(true);
  // H10/M14: surface fetch errors instead of silent null
  const [fetchError, setFetchError] = useState<string | null>(null);

  const fetchHousehold = async () => {
    try {
      const res = await apiFetch("/api/households/me");
      if (res.ok) {
        const data = await res.json();
        setHousehold(data ?? null);
        setFetchError(null);
      } else if (res.status === 404 || res.status === 204) {
        // User exists but has no household yet — this is normal for new signups
        setHousehold(null);
        setFetchError(null);
      } else {
        // Actual server error — surface it so guards don't redirect incorrectly
        setHousehold(null);
        setFetchError(`Server error (${res.status}). Please refresh.`);
      }
    } catch (err) {
      console.error("fetchHousehold network error:", err);
      setHousehold(null);
      setFetchError("Network error. Please check your connection and refresh.");
    }
  };

  const loadSession = useCallback(async (): Promise<AuthSession | null> => {
    if (!getAccessToken()) {
      setSession(null);
      setHousehold(null);
      return null;
    }
    try {
      // apiFetch refreshes the access token once on a 401 before giving up.
      const res = await apiFetch("/api/auth/me");
      if (!res.ok) {
        // Refresh was attempted and failed (or no refresh token): truly signed out.
        clearTokens();
        setSession(null);
        setHousehold(null);
        return null;
      }
      const data = await res.json();
      const next: AuthSession = {
        // getAccessToken() reflects any refresh that apiFetch may have performed
        access_token: getAccessToken() ?? "",
        user: normalizeUser(
          data.user,
          Array.isArray(data.connections) ? data.connections : [],
          typeof data.auth_method === "string" ? data.auth_method : undefined,
          typeof data.session_email === "string" ? data.session_email : undefined,
          typeof data.session_phone === "string" ? data.session_phone : undefined,
        ),
      };
      setSession(next);
      setHousehold((data.household as Household | null | undefined) ?? null);
      setFetchError(null);
      return next;
    } catch (err) {
      console.error("loadSession network error:", err);
      setFetchError("Network error. Please check your connection and refresh.");
      return null;
    }
  }, []);

  // M13: toggle loading during refreshHousehold so guards wait correctly
  const refreshHousehold = async () => {
    setLoading(true);
    if (getAccessToken()) {
      await fetchHousehold();
    } else {
      setHousehold(null);
    }
    setLoading(false);
  };

  useEffect(() => {
    const initializeAuth = async () => {
      setLoading(true);
      const sess = await loadSession();
      if (sess) {
        await fetchHousehold();
      }
      setLoading(false);
    };

    initializeAuth();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  const signOut = async () => {
    await logoutUser();
    setSession(null);
    setHousehold(null);
    setFetchError(null);
  };

  return (
    <AuthContext.Provider value={{ session, household, loading, fetchError, refreshHousehold, signOut, loadSession }}>
      {children}
    </AuthContext.Provider>
  );
}
