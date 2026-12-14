
import { useState } from "react";
import { Alert, BrandLogo, Card, CardContent, PageShell } from "@lh/ui";
import { isValidEmailOrPhone } from "@lh/ui/utils";
import { Navigate, useLocation, useNavigate, useSearchParams } from "react-router-dom";
import VerifyCodeForm from "@/modules/auth/components/VerifyCodeForm";
import {
  clearPendingOAuthLink,
  confirmPendingOAuthLink,
  getPendingOAuthLink,
  requestOtp,
  saveTokens,
  verifyOtp,
} from "@/lib/api";
import { useAuth } from "@/modules/auth/contexts/auth-context";

export default function VerifyPage() {
  const [searchParams] = useSearchParams();
  const identifier = searchParams.get("id");
  const location = useLocation();
  const navigate = useNavigate();
  const { loadSession } = useAuth();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const [devCode, setDevCode] = useState<string | undefined>(() => {
    const state = location.state as { devCode?: string } | null;
    return typeof state?.devCode === "string" ? state.devCode : undefined;
  });

  if (!identifier || !isValidEmailOrPhone(identifier)) {
    return <Navigate to="/login" replace />;
  }

  const handleVerify = async (code: string) => {
    setLoading(true);
    setError("");
    const result = await verifyOtp(identifier, code);

    if (!result.ok) {
      setLoading(false);
      setError(result.error);
      return;
    }

    // Store the new tokens and load the session into context.
    saveTokens(result.data.access_token, result.data.refresh_token);
    await loadSession();

    const pendingLink = getPendingOAuthLink();
    if (pendingLink) {
      clearPendingOAuthLink();
      const linkRes = await confirmPendingOAuthLink(pendingLink.token);
      setLoading(false);
      if (linkRes.ok) {
        const params = new URLSearchParams({ tab: "security" });
        if (linkRes.provider) params.set("connected", linkRes.provider);
        if (linkRes.link_code) params.set("link_code", linkRes.link_code);
        navigate(`/account?${params.toString()}`, { replace: true });
      } else {
        navigate(`/account?tab=security&error=${encodeURIComponent(linkRes.error)}`, { replace: true });
      }
      return;
    }

    setLoading(false);

    // H5: The verify response carries the household — returning users with a
    // household go to the dashboard, new users to onboarding.
    if (result.data.household) {
      navigate("/dashboard", { replace: true });
    } else {
      navigate("/auth/onboarding", { replace: true });
    }
  };

  const handleResend = async () => {
    setError("");
    const result = await requestOtp(identifier);
    if (!result.ok) {
      setError(result.error || "Failed to resend code");
      return;
    }
    if (result.dev_sms_code) {
      setDevCode(result.dev_sms_code);
    }
  };

  return (
    <PageShell maxWidth="md">
      <div className="mb-6 text-center flex flex-col items-center lh-enter-up">
        <BrandLogo size="lg" />
      </div>

      <Card variant="glass" className="w-full lh-enter-up" style={{ animationDelay: "60ms" }}>
        <CardContent className="p-5 sm:p-6">
          <VerifyCodeForm
            identifier={identifier}
            devCode={devCode}
            onVerify={handleVerify}
            onResend={handleResend}
            onCancel={() => navigate("/login", { replace: true })}
            cancelLabel="Cancel & use another email or phone"
            loading={loading}
          />
          {error && (
            <Alert variant="destructive" className="mt-4">
              {error}
            </Alert>
          )}
        </CardContent>
      </Card>
    </PageShell>
  );
}
