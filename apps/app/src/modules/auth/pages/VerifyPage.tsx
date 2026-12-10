import { useState } from "react";
import { Card, CardContent } from "@lh/ui";
import { useSearchParams, useNavigate } from "react-router-dom";
import LogoImage from "@lh/ui/assets/lh-branding/logo-horizontal.svg";
import VerifyCodeForm from "@/modules/auth/components/VerifyCodeForm";
import { requestOtp, saveTokens, verifyOtp } from "@/lib/api";
import { useAuth } from "@/modules/auth/contexts/auth-context";

export default function VerifyPage() {
  const [searchParams] = useSearchParams();
  // M2: Remove dead ?email= fallback — only read ?id=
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
    <div className="relative flex min-h-screen flex-col items-center justify-center overflow-hidden bg-background p-4 sm:p-8">
      {/* Subtle Premium Background Glow */}
      <div className="absolute top-[-10%] left-1/2 h-125 w-200 -translate-x-1/2 rounded-[100%] bg-primary/20 opacity-50 blur-[120px]" />

      <div className="z-10 flex w-full max-w-md flex-col items-center">
        {/* Brand Header */}
        <div className="mb-10 text-center flex flex-col items-center animate-in fade-in slide-in-from-bottom-4 duration-700">
          <img 
            src={LogoImage} 
            alt="Limitless Hoops Logo" 
            className="mb-8 w-48 object-contain drop-shadow-2xl sm:w-56 brightness-0 invert"
          />
        </div>

        {/* Glassmorphic Login Card */}
        <Card className="w-full border-white/10 bg-black/40 backdrop-blur-2xl shadow-2xl shadow-black/50 animate-in fade-in slide-in-from-bottom-6 duration-1000 delay-150 fill-mode-both">
          <CardContent className="pt-8 px-6 sm:px-8 pb-8">
            <VerifyCodeForm 
              identifier={identifier} 
              onVerify={handleVerify}
              onResend={handleResend}
              loading={loading}
            />
            {error && (
              <p className="mt-4 text-center text-sm font-medium text-red-400">
                {error}
              </p>
            )}
          </CardContent>
        </Card>
      </div>
    </div>
  );
}
