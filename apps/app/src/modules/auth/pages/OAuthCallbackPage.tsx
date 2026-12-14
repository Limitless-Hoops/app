import { useEffect, useRef, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { Alert, BrandLogo, Button, Card, CardContent, LoadingScreen, PageShell } from "@lh/ui";
import {
  clearPendingOAuthLink,
  confirmPendingOAuthCreate,
  exchangeOAuthCode,
  getPendingOAuth,
  savePendingOAuthLink,
  saveTokens,
  type PendingOAuthInfo,
} from "@/lib/api";
import { OAuthProviderIcon } from "@/modules/auth/components/OAuthProviderIcon";
import { useAuth } from "@/modules/auth/contexts/auth-context";

export default function OAuthCallbackPage() {
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const { loadSession } = useAuth();
  const [error, setError] = useState(() => searchParams.get("error") || "");
  const [pending, setPending] = useState<PendingOAuthInfo | null>(null);
  const [creating, setCreating] = useState(false);
  const handledRef = useRef(false);

  const code = searchParams.get("code");
  const pendingToken = searchParams.get("pending");

  useEffect(() => {
    if (handledRef.current || error) return;

    if (pendingToken) {
      handledRef.current = true;
      getPendingOAuth(pendingToken).then((res) => {
        if (!res.ok) {
          setError(res.error);
          return;
        }
        setPending(res.data);
      });
      return;
    }

    if (!code) {
      // eslint-disable-next-line react-hooks/set-state-in-effect
      setError("Missing sign-in code. Please try logging in again.");
      return;
    }
    handledRef.current = true;

    const complete = async () => {
      const result = await exchangeOAuthCode(code);
      if (!result.ok) {
        setError(result.error);
        return;
      }
      saveTokens(result.data.access_token, result.data.refresh_token);
      await loadSession();
      if (result.data.household) {
        navigate("/dashboard", { replace: true });
      } else {
        navigate("/auth/onboarding", { replace: true });
      }
    };

    complete();
  }, [code, error, loadSession, navigate, pendingToken]);

  const handleCreateAccount = async () => {
    if (!pending) return;
    setCreating(true);
    setError("");
    clearPendingOAuthLink();
    const res = await confirmPendingOAuthCreate(pending.token);
    if (!res.ok) {
      setCreating(false);
      setError(res.error);
      return;
    }
    saveTokens(res.data.access_token, res.data.refresh_token);
    await loadSession();
    setCreating(false);
    if (res.data.household) {
      navigate("/dashboard", { replace: true });
    } else {
      navigate("/auth/onboarding", { replace: true });
    }
  };

  const handleSignInToLink = () => {
    if (!pending) return;
    savePendingOAuthLink(pending.token, pending.provider_label);
    navigate("/login", { replace: true });
  };

  const handleCancel = () => {
    clearPendingOAuthLink();
    navigate("/login", { replace: true });
  };

  if (pending && !error) {
    return (
      <PageShell maxWidth="md">
        <div className="mb-6 text-center flex flex-col items-center lh-enter-up">
          <BrandLogo size="md" />
        </div>
        <Card variant="glass" className="w-full lh-enter-up" style={{ animationDelay: "60ms" }}>
          <CardContent className="p-5 sm:p-6 space-y-4">
            <div className="flex items-center gap-3">
              {pending.avatar_url ? (
                <img
                  src={pending.avatar_url}
                  alt=""
                  className="h-11 w-11 rounded-full object-cover border border-white/10"
                />
              ) : (
                <div className="h-11 w-11 rounded-full bg-zinc-800/80 border border-white/10 flex items-center justify-center">
                  <OAuthProviderIcon provider={pending.provider} className="h-5 w-5" />
                </div>
              )}
              <div className="min-w-0 flex-1">
                <p className="text-sm font-semibold text-white truncate">
                  {pending.display_name || pending.username || `${pending.provider_label} Account`}
                </p>
                {pending.email && (
                  <p className="text-xs text-zinc-400 truncate">{pending.email}</p>
                )}
              </div>
              <span className="inline-flex items-center gap-1.5 rounded-full bg-white/5 border border-white/10 px-2.5 py-1 text-xs text-zinc-300">
                <OAuthProviderIcon provider={pending.provider} className="h-3.5 w-3.5" />
                {pending.provider_label}
              </span>
            </div>

            <div className="space-y-1.5">
              <h1 className="text-lg font-semibold text-white">
                No account linked to this {pending.provider_label} login
              </h1>
              <p className="text-sm text-zinc-400">
                To prevent duplicate household accounts, please choose whether to link this{" "}
                {pending.provider_label} login to an existing Limitless Hoops account or create a new one.
              </p>
            </div>

            {pending.matched_secondary_hint && (
              <Alert variant="info" title="Existing account detected">
                This email is already saved as a secondary email on an existing Limitless Hoops account.
                Sign in with your primary email or phone to link {pending.provider_label} instead of creating a duplicate.
              </Alert>
            )}

            <div className="space-y-2.5 pt-1">
              <Button
                fullWidth
                onClick={handleSignInToLink}
                disabled={creating}
              >
                Sign in with Email/Phone to Link
              </Button>
              <Button
                fullWidth
                variant="surface"
                onClick={handleCreateAccount}
                disabled={creating}
              >
                {creating ? "Creating Account..." : "Create New Limitless Hoops Account"}
              </Button>
              <Button
                fullWidth
                variant="ghost"
                onClick={handleCancel}
                disabled={creating}
              >
                Cancel
              </Button>
            </div>
          </CardContent>
        </Card>
      </PageShell>
    );
  }

  if (!error) {
    return <LoadingScreen />;
  }

  return (
    <PageShell maxWidth="md">
      <div className="mb-6 text-center flex flex-col items-center lh-enter-up">
        <BrandLogo size="md" />
      </div>
      <Card variant="glass" className="w-full lh-enter-up" style={{ animationDelay: "60ms" }}>
        <CardContent className="p-5 sm:p-6 space-y-4">
          <Alert variant="destructive" title="Sign-In Could Not Be Completed">
            {error}
          </Alert>
          <Link to="/login" className="block">
            <Button fullWidth>
              Back to login
            </Button>
          </Link>
        </CardContent>
      </Card>
    </PageShell>
  );
}
