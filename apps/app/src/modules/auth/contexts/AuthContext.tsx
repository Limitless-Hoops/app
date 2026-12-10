import { createContext, useContext, useEffect, useState, useCallback } from "react";
import type { ReactNode } from "react";
import {
  apiFetch,
  clearTokens,
  getAccessToken,
  logoutUser,
} from "@/lib/api";
import type { AuthSession, AuthUser } from "@/lib/api";

interface AuthContextType {
  session: AuthSession | null;
  household: any | null;
  loading: boolean;
  fetchError: string | null;
  refreshHousehold: () => Promise<void>;
  signOut: () => Promise<void>;
  // Re-fetches /api/auth/me with the currently stored tokens and updates
  // the session. Called by the verify page right after OTP verification.
  // Resolves with the fresh session (or null when logged out).
  loadSession: () => Promise<AuthSession | null>;
}

const AuthContext = createContext<AuthContextType>({
  session: null,
  household: null,
  loading: true,
  fetchError: null,
  refreshHousehold: async () => {},
  signOut: async () => {},
  loadSession: async () => null,
});

// Normalizes the raw user object from GET /api/auth/me into the frontend's
// AuthUser shape (derives a top-level `email` from the primary email row).
function normalizeUser(raw: any): AuthUser {
  const emails: any[] = raw?.emails ?? [];
  const phones: any[] = raw?.phones ?? [];
  const primaryEmail =
    emails.find((e) => e.is_primary)?.email ?? emails[0]?.email ?? "";
  return {
    id: raw?.id ?? "",
    email: primaryEmail,
    first_name: raw?.first_name,
    last_name: raw?.last_name,
    dob: raw?.dob,
    emails,
    phones,
  };
}

export function AuthProvider({ children }: { children: ReactNode }) {
  const [session, setSession] = useState<AuthSession | null>(null);
  const [household, setHousehold] = useState<any | null>(null);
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
        user: normalizeUser(data.user),
      };
      setSession(next);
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

export const useAuth = () => useContext(AuthContext);