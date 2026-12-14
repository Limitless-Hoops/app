import type { ReactNode } from "react";
import { Navigate } from "react-router-dom";
import { LoadingScreen } from "@lh/ui";
import { useAuth } from "../contexts/auth-context";
import { AccountLifecycleGate } from "../components/AccountLifecycleGate";

function isInactiveAccount(status?: string) {
  return status === "disabled" || status === "pending_deletion";
}

export function ProtectedRoute({ children }: { children: ReactNode }) {
  const { session, household, loading } = useAuth();

  if (loading) return <LoadingScreen />;

  if (!session) {
    return <Navigate to="/login" replace />;
  }

  if (isInactiveAccount(session.user.account_status)) {
    return <AccountLifecycleGate />;
  }

  if (!household) {
    return <Navigate to="/auth/onboarding" replace />;
  }

  return <>{children}</>;
}

export function PublicRoute({ children }: { children: ReactNode }) {
  const { session, household, loading } = useAuth();

  if (loading) return <LoadingScreen />;

  if (session) {
    if (household) {
      return <Navigate to="/dashboard" replace />;
    } else {
      return <Navigate to="/auth/onboarding" replace />;
    }
  }

  return <>{children}</>;
}

export function OnboardingRoute({ children }: { children: ReactNode }) {
  const { session, household, loading } = useAuth();

  if (loading) return <LoadingScreen />;

  if (!session) {
    return <Navigate to="/login" replace />;
  }

  if (isInactiveAccount(session.user.account_status)) {
    return <AccountLifecycleGate />;
  }

  if (household) {
    return <Navigate to="/dashboard" replace />;
  }

  return <>{children}</>;
}
