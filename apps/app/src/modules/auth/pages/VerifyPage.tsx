import { normalizePhoneForAPI } from "@lh/ui/utils";
import { useState } from "react";
import { Alert, BrandLogo, Card, CardContent, PageShell } from "@lh/ui";
import { useSearchParams, useNavigate } from "react-router-dom";
import VerifyCodeForm from "@/modules/auth/components/VerifyCodeForm";
import { supabase } from "@/lib/supabase";
import { useAuth } from "@/modules/auth/contexts/AuthContext";

export default function VerifyPage() {
  const [searchParams] = useSearchParams();
  const identifier = searchParams.get("id");
  const navigate = useNavigate();
  const { household } = useAuth();
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);

  if (!identifier) {
    navigate("/login", { replace: true });
    return null;
  }

  const isEmail = identifier.includes("@");

  const handleVerify = async (code: string) => {
    setLoading(true);
    setError("");

    const verifyPayload: any = {
      token: code,
      type: isEmail ? "email" : "sms",
    };

    if (isEmail) {
      verifyPayload.email = identifier;
    } else {
      verifyPayload.phone = normalizePhoneForAPI(identifier);
    }

    const { error } = await supabase.auth.verifyOtp(verifyPayload);

    setLoading(false);

    if (error) {
      setError(error.message);
      return;
    }

    if (household) {
      navigate("/dashboard", { replace: true });
    } else {
      navigate("/auth/onboarding", { replace: true });
    }
  };

  const handleResend = async () => {
    setError("");
    if (isEmail) {
      await supabase.auth.signInWithOtp({ email: identifier });
    } else {
      await supabase.auth.signInWithOtp({ phone: normalizePhoneForAPI(identifier) });
    }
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
