import { isValidEmailOrPhone, formatPhone } from "@lh/ui/utils";
import { useEffect, useState } from "react";
import {
  Alert,
  BrandLogo,
  Button,
  Card,
  CardContent,
  Divider,
  Input,
  PageShell,
} from "@lh/ui";
import { company } from "@lh/ui/brand";
import { useNavigate, useSearchParams, Link } from "react-router-dom";
import { fetchOAuthProviders, getOAuthLoginUrl, navigateExternal, requestOtp, type OAuthProviderInfo } from "@/lib/api";
import { OAuthProviderIcon } from "@/modules/auth/components/OAuthProviderIcon";

const DEFAULT_PROVIDERS: OAuthProviderInfo[] = [
  { id: "facebook", label: "Facebook", enabled: false, supports_email: true, available_capabilities: ["sign_in"] },
  { id: "x", label: "X", enabled: false, supports_email: false, available_capabilities: ["sign_in"] },
  { id: "microsoft", label: "Microsoft", enabled: false, supports_email: true, available_capabilities: ["sign_in"] },
  { id: "apple", label: "Apple", enabled: false, supports_email: true, available_capabilities: ["sign_in"] },
  { id: "google", label: "Google", enabled: false, supports_email: true, available_capabilities: ["sign_in"] },
];

export default function LoginPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const [oauthError, setOauthError] = useState(() => searchParams.get("error") || "");
  const [providers, setProviders] = useState<OAuthProviderInfo[]>(DEFAULT_PROVIDERS);
  const [identifier, setIdentifier] = useState("");
  const isPhoneInput = /^\d{10}$/.test(identifier.replace(/\D/g, "")) && !/[a-zA-Z@]/.test(identifier);
  const [error, setError] = useState("");
  const [loading, setLoading] = useState(false);
  const navigate = useNavigate();

  useEffect(() => {
    if (searchParams.get("error")) {
      const next = new URLSearchParams(searchParams);
      next.delete("error");
      setSearchParams(next, { replace: true });
    }
  }, [searchParams, setSearchParams]);

  useEffect(() => {
    let active = true;
    fetchOAuthProviders().then((list) => {
      if (active && list.length > 0) {
        setProviders(list);
      }
    });
    return () => {
      active = false;
    };
  }, []);

  const handleSendCode = async (e: React.FormEvent) => {
    e.preventDefault();
    const val = identifier.trim();
    if (!val) {
      setError("Email address is required");
      return;
    }
    // The self-hosted auth API issues email codes only for now.
    if (!val.includes("@")) {
      setError("Phone sign-in is coming soon — please use your email address");
      return;
    }
    // M1: validate format before hitting the API
    if (!isValidEmailOrPhone(val)) {
      setError("Please enter a valid email address");
      return;
    }
    setLoading(true);
    const result = await requestOtp(val);
    setLoading(false);

    if (!result.ok) {
      setError(result.error || "Failed to send code");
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
          {oauthError && (
            <Alert variant="destructive" onDismiss={() => setOauthError("")} className="mb-5">
              {oauthError}
            </Alert>
          )}

          {/* Social Auth Grid */}
          <div className="flex flex-wrap justify-center gap-2.5">
            {providers.map((provider) => {
              const disabled = !provider.enabled;
              return (
                <Button
                  key={provider.id}
                  type="button"
                  variant="outline"
                  aria-disabled={disabled}
                  onClick={() => {
                    if (!disabled) {
                      navigateExternal(getOAuthLoginUrl(provider.id));
                    }
                  }}
                  className={`group relative h-12 min-w-[108px] flex-1 basis-[calc(50%-0.375rem)] sm:basis-[calc(33.333%-0.5rem)] border border-white/10 bg-black transition-all font-semibold shadow-sm overflow-hidden ${
                    disabled ? "text-white/40 cursor-not-allowed" : "text-white hover:bg-white/10"
                  }`}
                >
                  <div
                    className={`flex items-center justify-center gap-2 transition-transform duration-300 ${
                      disabled ? "group-hover:-translate-y-12" : ""
                    }`}
                  >
                    <OAuthProviderIcon provider={provider.id} />
                    <span>{provider.label}</span>
                  </div>
                  {disabled && (
                    <div className="absolute inset-0 flex items-center justify-center translate-y-12 transition-transform duration-300 group-hover:translate-y-0 text-xs text-white/70">
                      Not Configured
                    </div>
                  )}
                </Button>
              );
            })}
          </div>

          <Divider label="Or continue with code" />

          {/* Magic OTP Form */}
          <form onSubmit={handleSendCode} noValidate className="space-y-5">
            <div className="space-y-2">
              <Input
                type="text"
                placeholder="Email address"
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

                  let stripped = val.replace(/[()\s-]/g, "");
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
              <p className="text-[11px] text-white/40 pt-1">We'll email you a 6-digit login code.</p>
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
