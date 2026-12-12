
import { useState } from "react";
import { Alert, BrandLogo, Card, CardContent, PageShell } from "@lh/ui";
import { useSearchParams, useNavigate } from "react-router-dom";
import VerifyCodeForm from "@/modules/auth/components/VerifyCodeForm";
import { requestOtp, saveTokens, verifyOtp } from "@/lib/api";
import { useAuth } from "@/modules/auth/contexts/auth-context";

export default function VerifyPage() {
  const [searchParams] = useSearchParams();
  const identifier = searchParams.get("id");
  const navigate = useNavigate();
  const { loadSession } = useAuth();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  // Only email identifiers are issued now; send stragglers (or phone ids from
  // old links) back to login.
  if (!identifier || !identifier.includes("@")) {
    navigate("/login", { replace: true });
    return null;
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
    await requestOtp(identifier);
  };

  return (
    <PageShell maxWidth="md">
      <div className="mb-10 text-center flex flex-col items-center animate-in fade-in slide-in-from-bottom-4 duration-700">
        <BrandLogo size="lg" className="drop-shadow-2xl" />
      </div>

      <Card variant="glass" className="w-full animate-in fade-in slide-in-from-bottom-6 duration-1000 delay-150 fill-mode-both">
        <CardContent className="pt-8 px-6 sm:px-8 pb-8">
          <VerifyCodeForm
            identifier={identifier}
            onVerify={handleVerify}
            onResend={handleResend}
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
