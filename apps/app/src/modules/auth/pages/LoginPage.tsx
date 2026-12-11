import { normalizePhoneForAPI, isValidEmailOrPhone, formatPhone } from "@lh/ui/utils";
import { useState } from "react";
import {
  BrandLogo,
  Button,
  Card,
  CardContent,
  Divider,
  Input,
  PageShell,
  SocialProviderIcon,
  type SocialProvider,
} from "@lh/ui";
import { company } from "@lh/ui/brand";
import { useNavigate, Link } from "react-router-dom";
import { supabase } from "@/lib/supabase";

const SOCIAL_PROVIDERS: Array<{
  id: SocialProvider;
  label: string;
  disabled: boolean;
}> = [
  { id: "google", label: "Google", disabled: false },
  { id: "facebook", label: "Facebook", disabled: false },
  { id: "apple", label: "Apple", disabled: true },
];

export default function LoginPage() {
  const [identifier, setIdentifier] = useState("");
  const isPhoneInput = /^\d{10}$/.test(identifier.replace(/\D/g, "")) && !/[a-zA-Z@]/.test(identifier);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const navigate = useNavigate();

  const handleSendCode = async (e: React.FormEvent) => {
    e.preventDefault();
    const val = identifier.trim();
    if (!val) {
      setError("Email address or phone number is required");
      return;
    }
    if (!isValidEmailOrPhone(val)) {
      setError("Please enter a valid email address or US/Canadian phone number");
      return;
    }

    setLoading(true);
    let authError = null;

    if (val.includes("@")) {
      const { error } = await supabase.auth.signInWithOtp({ email: val });
      authError = error;
    } else {
      const { error } = await supabase.auth.signInWithOtp({ phone: normalizePhoneForAPI(val) });
      authError = error;
    }

    setLoading(false);

    if (authError) {
      setError(authError.message);
      return;
    }

    navigate(`/auth/verify?id=${encodeURIComponent(val)}`);
  };

  return (
    <PageShell maxWidth="md">
      {/* Brand Header */}
      <div className="mb-10 text-center flex flex-col items-center animate-in fade-in slide-in-from-bottom-4 duration-700">
        <BrandLogo size="lg" className="mb-8 drop-shadow-2xl" />
        <h1 className="text-3xl font-extrabold uppercase tracking-tight text-white sm:text-4xl">
          {company.motto}.
        </h1>
        <p className="mt-3 text-sm text-white/60 sm:text-base font-medium">
          Sign in or create an account to manage your household.
        </p>
      </div>

      {/* Glassmorphic Login Card */}
      <Card variant="glass" className="w-full animate-in fade-in slide-in-from-bottom-6 duration-1000 delay-150 fill-mode-both">
        <CardContent className="p-6 sm:p-8">
          {/* Social Auth Grid */}
          <div className="grid grid-cols-3 gap-3">
            {SOCIAL_PROVIDERS.map((provider) => (
              <Button
                key={provider.id}
                type="button"
                variant="outline"
                aria-disabled={provider.disabled}
                onClick={() => {
                  if (!provider.disabled) {
                    supabase.auth.signInWithOAuth({
                      provider: provider.id as any,
                      options: { redirectTo: window.location.origin + "/dashboard" },
                    });
                  }
                }}
                className={`group relative h-12 w-full border border-white/10 bg-black transition-all font-semibold shadow-sm overflow-hidden ${
                  provider.disabled ? "text-white/40 cursor-not-allowed" : "text-white hover:bg-white/10"
                }`}
              >
                <div
                  className={`flex items-center justify-center gap-2 transition-transform duration-300 ${
                    provider.disabled ? "group-hover:-translate-y-12" : ""
                  }`}
                >
                  <SocialProviderIcon provider={provider.id} />
                  {provider.label}
                </div>
                {provider.disabled && (
                  <div className="absolute inset-0 flex items-center justify-center translate-y-12 transition-transform duration-300 group-hover:translate-y-0 text-white/70">
                    Unavailable
                  </div>
                )}
              </Button>
            ))}
          </div>

          <Divider label="Or continue with code" />

          {/* Magic OTP Form */}
          <form onSubmit={handleSendCode} noValidate className="space-y-5">
            <div className="space-y-2">
              <Input
                type="text"
                placeholder="Email address or phone number"
                className="h-14 text-base"
                value={identifier}
                error={error}
                prefixText={isPhoneInput ? "+1" : undefined}
                spellCheck={false}
                autoComplete="username"
                onChange={(e) => {
                  const val = e.target.value;
                  const hasLettersOrAt = /[a-zA-Z@]/.test(val);

                  if (hasLettersOrAt) {
                    setIdentifier(val);
                    if (error) setError("");
                    return;
                  }

                  let stripped = val.replace(/[\(\)\-\s]/g, "");
                  if (stripped.startsWith("+1")) {
                    stripped = stripped.replace("+1", "1");
                  }

                  if (/^\d+$/.test(stripped)) {
                    if (stripped.length === 11 && stripped.startsWith("1")) {
                      stripped = stripped.substring(1);
                    }
                    if (stripped.length === 10) {
                      setIdentifier(formatPhone(stripped));
                    } else {
                      setIdentifier(stripped);
                    }
                  } else {
                    setIdentifier(stripped);
                  }

                  if (error) setError("");
                }}
              />
              <p className="text-[11px] text-white/40 pt-1">Only US/Canadian numbers are allowed.</p>
            </div>
            <Button type="submit" size="lg" className="w-full" disabled={loading}>
              {loading ? "Sending Code..." : "Send Login Code"}
            </Button>
          </form>
        </CardContent>
      </Card>

      <p className="mt-8 max-w-sm text-center text-xs font-medium text-white/40 sm:text-sm animate-in fade-in duration-1000 delay-300 fill-mode-both">
        By continuing, you agree to our{" "}
        <Link to="/terms" className="cursor-pointer text-white/60 underline underline-offset-2 transition-colors hover:text-white">
          Terms of Service
        </Link>{" "}
        and{" "}
        <Link to="/privacy" className="cursor-pointer text-white/60 underline underline-offset-2 transition-colors hover:text-white">
          Privacy Policy
        </Link>
        .
      </p>
    </PageShell>
  );
}
