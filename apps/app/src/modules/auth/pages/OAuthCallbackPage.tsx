import { useEffect, useRef, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router-dom";
import { Alert, BrandLogo, Button, Card, CardContent, LoadingScreen, PageShell } from "@lh/ui";
import { exchangeOAuthCode, saveTokens } from "@/lib/api";
import { useAuth } from "@/modules/auth/contexts/auth-context";

export default function OAuthCallbackPage() {
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const { loadSession } = useAuth();
  const [error, setError] = useState(() => searchParams.get("error") || "");
  const handledRef = useRef(false);

  const code = searchParams.get("code");

  useEffect(() => {
    if (handledRef.current || error) return;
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
  }, [code, error, loadSession, navigate]);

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
