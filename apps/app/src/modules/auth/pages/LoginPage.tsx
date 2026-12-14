import { isValidEmailOrPhone, formatPhone, normalizePhoneForAPI } from "@lh/ui/utils";
import { useEffect, useState } from "react";
import {
  Alert,
  BrandLogo,
  BrandMotto,
  Button,
  Card,
  CardContent,
  Divider,
  Input,
  PageShell,
} from "@lh/ui";
import { useNavigate, useSearchParams, Link } from "react-router-dom";
import {
  clearPendingOAuthLink,
  fetchAuthConfig,
  fetchOAuthProviders,
  getOAuthLoginUrl,
  getPendingOAuthLink,
  navigateExternal,
  requestOtp,
  type OAuthProviderInfo,
} from "@/lib/api";
import { OAuthProviderIcon } from "@/modules/auth/components/OAuthProviderIcon";

const DEFAULT_PROVIDERS: OAuthProviderInfo[] = [
  { id: "facebook", label: "Facebook", enabled: false, supports_email: true, available_capabilities: ["sign_in"] },
  { id: "x", label: "X", enabled: false, supports_email: false, available_capabilities: ["sign_in"] },
  { id: "apple", label: "Apple", enabled: false, supports_email: true, available_capabilities: ["sign_in"] },
  { id: "google", label: "Google", enabled: false, supports_email: true, available_capabilities: ["sign_in"] },
];

export default function LoginPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const [oauthError, setOauthError] = useState(() => searchParams.get("error") || "");
  const [pendingOAuth, setPendingOAuth] = useState(() => getPendingOAuthLink());
  const [providers, setProviders] = useState<OAuthProviderInfo[]>(DEFAULT_PROVIDERS);
  const [phoneLoginEnabled, setPhoneLoginEnabled] = useState(true);
  const [identifier, setIdentifier] = useState("");
  const isPhoneInput =
    phoneLoginEnabled &&
    /^\d{10}$/.test(identifier.replace(/\D/g, "")) &&
    !/[a-zA-Z@]/.test(identifier);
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
    fetchAuthConfig().then((cfg) => {
      if (active) {
        setPhoneLoginEnabled(cfg.phone_login_enabled);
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
      setError(phoneLoginEnabled ? "Email address or phone number is required" : "Email address is required");
      return;
    }
    if (!phoneLoginEnabled && !val.includes("@")) {
      setError("Phone sign-in is currently disabled — please use your email address");
      return;
    }
    // M1: validate format before hitting the API
    if (!isValidEmailOrPhone(val)) {
      setError(
        phoneLoginEnabled
          ? "Please enter a valid email address or 10-digit phone number"
          : "Please enter a valid email address",
      );
      return;
    }

    const normalizedId = val.includes("@") ? val : normalizePhoneForAPI(val);
    setLoading(true);
    const result = await requestOtp(normalizedId);
    setLoading(false);

    if (!result.ok) {
      setError(result.error || "Failed to send code");
      return;
    }

    navigate(
      `/auth/verify?id=${encodeURIComponent(normalizedId)}`,
      result.dev_sms_code ? { state: { devCode: result.dev_sms_code } } : undefined,
    );
  };

  return (
    <PageShell maxWidth="md">
      {/* Brand Header */}
      <div className="mb-6 text-center flex flex-col items-center lh-enter-up">
        <BrandLogo size="lg" className="mb-4" />
        <BrandMotto as="h1" size="md" variant="default" />
        <p className="mt-1.5 text-sm text-zinc-400">
          Sign in or create an account to manage your household.
        </p>
      </div>

      {/* Glassmorphic Login Card */}
      <Card variant="glass" className="w-full lh-enter-up" style={{ animationDelay: "60ms" }}>
        <CardContent className="p-5 sm:p-6">
          {oauthError && (
            <Alert variant="destructive" onDismiss={() => setOauthError("")} className="mb-4">
              {oauthError}
            </Alert>
          )}
          {pendingOAuth && (
            <Alert
              variant="info"
              title={`Linking ${pendingOAuth.providerLabel}`}
              onDismiss={() => {
                clearPendingOAuthLink();
                setPendingOAuth(null);
              }}
              className="mb-4"
            >
              Sign in with your email or phone below to finish linking your {pendingOAuth.providerLabel} account.
            </Alert>
          )}

          {/* Social Auth Grid */}
          <div className="grid grid-cols-2 gap-2.5">
            {providers.map((provider) => {
              const disabled = !provider.enabled;
              return (
                <Button
                  key={provider.id}
                  type="button"
                  variant="surface"
                  fullWidth
                  aria-disabled={disabled}
                  onClick={() => {
                    if (!disabled) {
                      navigateExternal(getOAuthLoginUrl(provider.id));
                    }
                  }}
                  className={`group relative overflow-hidden ${
                    disabled ? "text-zinc-500 cursor-not-allowed hover:bg-surface" : ""
                  }`}
                >
                  <div
                    className={`flex items-center justify-center gap-2 transition-transform duration-200 ${
                      disabled ? "group-hover:-translate-y-9" : ""
                    }`}
                  >
                    <OAuthProviderIcon provider={provider.id} />
                    <span>{provider.label}</span>
                  </div>
                  {disabled && (
                    <div className="absolute inset-0 flex items-center justify-center translate-y-9 transition-transform duration-200 group-hover:translate-y-0 text-xs text-zinc-400">
                      Unavailable
                    </div>
                  )}
                </Button>
              );
            })}
          </div>

          <Divider label="Or continue with code" />

          {/* Magic OTP Form */}
          <form onSubmit={handleSendCode} noValidate className="space-y-4">
            <div className="space-y-1.5">
              <Input
                type="text"
                placeholder={phoneLoginEnabled ? "Email address or phone number" : "Email address"}
                value={identifier}
                error={error}
                prefixText={isPhoneInput ? "+1" : undefined}
                spellCheck={false}
                autoComplete="username"
                onChange={(e) => {
                  const val = e.target.value;
                  const hasLettersOrAt = /[a-zA-Z@]/.test(val);

                  if (!phoneLoginEnabled || hasLettersOrAt) {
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
              <p className="text-[11px] text-zinc-500 pt-0.5">
                {isPhoneInput
                  ? "We'll text you a 6-digit login code."
                  : phoneLoginEnabled
                  ? "We'll email or text you a 6-digit login code."
                  : "We'll email you a 6-digit login code."}
              </p>
            </div>
            <Button type="submit" fullWidth loading={loading}>
              {loading ? "Sending code..." : "Send login code"}
            </Button>
            <div className="pt-1 text-center">
              <Link
                to="/auth/recover"
                className="text-xs text-zinc-400 underline underline-offset-2 transition-colors hover:text-white"
              >
                Lost access to all sign-in methods?
              </Link>
            </div>
          </form>
        </CardContent>
      </Card>

      <p className="mt-5 max-w-sm text-center text-xs text-zinc-500 lh-enter-fade" style={{ animationDelay: "120ms" }}>
        By continuing, you agree to our{" "}
        <Link to="/terms" className="cursor-pointer text-zinc-400 underline underline-offset-2 transition-colors hover:text-white">
          Terms of Service
        </Link>{" "}
        and{" "}
        <Link to="/privacy" className="cursor-pointer text-zinc-400 underline underline-offset-2 transition-colors hover:text-white">
          Privacy Policy
        </Link>
        .
      </p>
    </PageShell>
  );
}
