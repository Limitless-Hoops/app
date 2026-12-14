import { useEffect, useState } from "react";
import { Navigate, useNavigate } from "react-router-dom";
import {
  Alert,
  Badge,
  BrandLogo,
  Button,
  Card,
  CardContent,
  FormField,
  LoadingScreen,
  PageShell,
} from "@lh/ui";
import {
  API_BASE,
  completeAccountRecovery,
  fetchMyConnections,
  saveTokens,
  type ConnectedAccount,
} from "@/lib/api";
import { useAuth } from "@/modules/auth/contexts/auth-context";

export default function RecoveryCompletePage() {
  const navigate = useNavigate();
  const { session, household, loading, loadSession } = useAuth();

  const [selectedEmailId, setSelectedEmailId] = useState<string>(
    () => session?.user?.emails?.find((e) => e.is_verified && e.is_primary)?.id || "",
  );
  const [newEmail, setNewEmail] = useState("");
  const [replaceEmailId, setReplaceEmailId] = useState("");
  const [pendingVerifyEmail, setPendingVerifyEmail] = useState<{ id: string; email: string } | null>(null);
  const [verifyCode, setVerifyCode] = useState("");
  const [revokeConnIds, setRevokeConnIds] = useState<string[]>([]);
  const [connections, setConnections] = useState<ConnectedAccount[]>([]);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  useEffect(() => {
    if (!session?.access_token) return;
    fetchMyConnections().then(setConnections);
  }, [session?.access_token]);

  if (loading) return <LoadingScreen />;
  if (!session) return <Navigate to="/login" replace />;

  const emails = session.user.emails || [];
  const authHeader = { Authorization: `Bearer ${session.access_token}` };

  const handleAddOrReplaceEmail = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    const trimmed = newEmail.trim();
    if (!trimmed.includes("@")) {
      setError("Please enter a valid email address.");
      return;
    }
    setBusy(true);
    try {
      // If user already has 2 emails and selected one to replace, update it in place; otherwise add.
      if (emails.length >= 2) {
        const targetId = replaceEmailId || emails.find((em) => em.is_primary)?.id || emails[0].id;
        const res = await fetch(`${API_BASE}/api/users/me/emails/${targetId}`, {
          method: "PUT",
          headers: { ...authHeader, "Content-Type": "application/json" },
          body: JSON.stringify({ value: trimmed }),
        });
        const data = await res.json().catch(() => ({}));
        if (!res.ok) {
          throw new Error(data.error || "Could not update email address");
        }
        setPendingVerifyEmail({ id: targetId, email: trimmed });
      } else {
        const res = await fetch(`${API_BASE}/api/users/me/emails`, {
          method: "POST",
          headers: { ...authHeader, "Content-Type": "application/json" },
          body: JSON.stringify({ email: trimmed }),
        });
        const data = await res.json().catch(() => ({}));
        if (!res.ok || !data.email?.id) {
          throw new Error(data.error || "Could not add email address");
        }
        setPendingVerifyEmail({ id: data.email.id, email: trimmed });
      }
      setNewEmail("");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to prepare email verification");
    } finally {
      setBusy(false);
    }
  };

  const handleVerifyNewEmail = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!pendingVerifyEmail) return;
    setError("");
    setBusy(true);
    try {
      const res = await fetch(`${API_BASE}/api/users/me/emails/${pendingVerifyEmail.id}/verify`, {
        method: "POST",
        headers: { ...authHeader, "Content-Type": "application/json" },
        body: JSON.stringify({ code: verifyCode.trim() }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        throw new Error(data.error || "Verification code did not match");
      }
      setSelectedEmailId(pendingVerifyEmail.id);
      setPendingVerifyEmail(null);
      setVerifyCode("");
      await loadSession();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Email verification failed");
    } finally {
      setBusy(false);
    }
  };

  const toggleRevokeConn = (id: string) => {
    setRevokeConnIds((prev) => (prev.includes(id) ? prev.filter((x) => x !== id) : [...prev, id]));
  };

  const handleFinishRecovery = async () => {
    setError("");
    setBusy(true);
    const res = await completeAccountRecovery({
      promote_email_id: selectedEmailId || undefined,
      revoke_connection_ids: revokeConnIds,
    });
    if (!res.ok) {
      setBusy(false);
      setError(res.error);
      return;
    }
    saveTokens(res.data.access_token, res.data.refresh_token);
    await loadSession();
    setBusy(false);
    navigate(household ? "/account?tab=security" : "/auth/onboarding", { replace: true });
  };

  return (
    <PageShell maxWidth="md">
      <div className="mb-6 text-center flex flex-col items-center lh-enter-up">
        <BrandLogo size="md" />
      </div>

      <Card variant="glass" className="w-full lh-enter-up" style={{ animationDelay: "50ms" }}>
        <CardContent className="p-5 sm:p-6 space-y-5">
          <div>
            <h1 className="text-lg sm:text-xl font-semibold text-white">Secure Your Recovered Account</h1>
            <p className="text-xs sm:text-sm text-zinc-400 mt-1">
              All previous sessions have been signed out. Confirm or set a primary login email you currently control.
            </p>
          </div>

          <Alert variant="info">
            For your security, any prior refresh tokens were revoked and a security notice was sent to your verified emails.
          </Alert>

          {error && (
            <Alert variant="destructive" onDismiss={() => setError("")}>
              {error}
            </Alert>
          )}

          {/* Step 1: Choose or Verify Primary Email */}
          <div className="space-y-2.5">
            <h2 className="text-xs font-semibold uppercase tracking-wider text-zinc-300">
              1. Primary Sign-In Email
            </h2>
            {emails.map((em) => {
              const selected = selectedEmailId === em.id;
              return (
                <button
                  key={em.id}
                  type="button"
                  disabled={!em.is_verified}
                  onClick={() => setSelectedEmailId(em.id)}
                  className={`w-full text-left rounded-lg border px-3.5 py-2.5 flex items-center justify-between gap-2 transition-colors ${
                    !em.is_verified
                      ? "border-white/[0.06] bg-white/[0.01] text-zinc-500 cursor-not-allowed"
                      : selected
                      ? "border-(--lh-accent)/70 bg-(--lh-accent)/15 text-white cursor-pointer"
                      : "border-white/[0.08] bg-white/[0.02] text-zinc-300 hover:border-white/20 cursor-pointer"
                  }`}
                >
                  <span className="text-xs sm:text-sm font-medium truncate">{em.email}</span>
                  <div className="flex items-center gap-1.5 shrink-0">
                    {em.is_primary && <Badge variant="outline" size="xs">Current Primary</Badge>}
                    {em.is_verified ? (
                      <Badge variant="success" size="xs">Verified</Badge>
                    ) : (
                      <Badge variant="warning" size="xs">Unverified</Badge>
                    )}
                  </div>
                </button>
              );
            })}

            {!pendingVerifyEmail ? (
              <form onSubmit={handleAddOrReplaceEmail} className="pt-2 space-y-2">
                <FormField
                  inputSize="sm"
                  label={
                    emails.length >= 2
                      ? "Or replace an existing email with a new accessible one"
                      : "Or add a brand-new email address"
                  }
                  type="email"
                  placeholder="new-email@example.com"
                  value={newEmail}
                  onChange={(e) => setNewEmail(e.target.value)}
                />
                {emails.length >= 2 && (
                  <div className="flex flex-wrap items-center gap-1.5 text-[11px] text-zinc-400">
                    <span>Replace:</span>
                    {emails.map((em) => (
                      <button
                        key={em.id}
                        type="button"
                        onClick={() => setReplaceEmailId(em.id)}
                        className={`rounded-full px-2.5 py-0.5 border cursor-pointer ${
                          (replaceEmailId || emails.find((x) => x.is_primary)?.id || emails[0].id) === em.id
                            ? "border-(--lh-accent)/60 bg-(--lh-accent)/20 text-white"
                            : "border-white/10 text-zinc-400"
                        }`}
                      >
                        {em.email}
                      </button>
                    ))}
                  </div>
                )}
                <Button type="submit" size="sm" variant="surface" disabled={!newEmail.trim() || busy}>
                  Send Verification Code to New Email
                </Button>
              </form>
            ) : (
              <form onSubmit={handleVerifyNewEmail} className="pt-2 space-y-2.5 rounded-lg border border-white/10 bg-black/25 p-3">
                <p className="text-xs text-zinc-300">
                  Enter the 6-digit code sent to <strong>{pendingVerifyEmail.email}</strong>:
                </p>
                <FormField
                  inputSize="sm"
                  label="Verification Code"
                  placeholder="123456"
                  value={verifyCode}
                  onChange={(e) => setVerifyCode(e.target.value)}
                  required
                />
                <div className="flex gap-2">
                  <Button type="button" size="sm" variant="ghost" onClick={() => setPendingVerifyEmail(null)}>
                    Cancel
                  </Button>
                  <Button type="submit" size="sm" loading={busy}>
                    Verify &amp; Select Email
                  </Button>
                </div>
              </form>
            )}
          </div>

          {/* Step 2: Optional OAuth Disconnection */}
          {connections.length > 0 && (
            <div className="space-y-2 pt-2 border-t border-white/[0.08]">
              <h2 className="text-xs font-semibold uppercase tracking-wider text-zinc-300">
                2. Unlink Any Compromised Social Logins (Optional)
              </h2>
              {connections.map((conn) => {
                const checked = revokeConnIds.includes(conn.id);
                return (
                  <label
                    key={conn.id}
                    className="flex items-center justify-between gap-2 rounded-lg border border-white/[0.08] bg-white/[0.02] px-3 py-2 text-xs text-zinc-300 cursor-pointer"
                  >
                    <span>
                      <strong className="capitalize">{conn.provider}</strong>{" "}
                      <span className="text-zinc-400">({conn.email || conn.display_name || "Linked"})</span>
                    </span>
                    <input
                      type="checkbox"
                      checked={checked}
                      onChange={() => toggleRevokeConn(conn.id)}
                      className="accent-(--lh-accent)"
                    />
                  </label>
                );
              })}
            </div>
          )}

          <div className="pt-2 flex flex-col gap-2">
            <Button fullWidth onClick={handleFinishRecovery} loading={busy}>
              Finish &amp; Open Account Settings
            </Button>
          </div>
        </CardContent>
      </Card>
    </PageShell>
  );
}
