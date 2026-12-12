import { createContext, useContext } from "react";
import type { AuthSession, Household } from "@/lib/api";

export interface AuthContextType {
  session: AuthSession | null;
  household: Household | null;
  loading: boolean;
  fetchError: string | null;
  refreshHousehold: () => Promise<void>;
  signOut: () => Promise<void>;
  // Re-fetches /api/auth/me with the currently stored tokens and updates
  // the session. Called by the verify page right after OTP verification.
  // Resolves with the fresh session (or null when logged out).
  loadSession: () => Promise<AuthSession | null>;
}

export const AuthContext = createContext<AuthContextType>({
  session: null,
  household: null,
  loading: true,
  fetchError: null,
  refreshHousehold: async () => {},
  signOut: async () => {},
  loadSession: async () => null,
});

export function useAuth(): AuthContextType {
  return useContext(AuthContext);
}
