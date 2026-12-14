import { useState } from "react";
import { Alert, Badge, Button, Card, CardContent, PageShell } from "@lh/ui";
import { cancelAccountDeletion, reactivateMyAccount } from "@/lib/api";
import { useAuth } from "../contexts/auth-context";

export function AccountLifecycleGate() {
  const { session, loadSession, signOut } = useAuth();
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");

  const status = session?.user?.account_status;
  const isPendingDeletion = status === "pending_deletion";
  const scheduledFor = session?.user?.deletion_scheduled_for
    ? new Date(session.user.deletion_scheduled_for).toLocaleDateString(undefined, {
        weekday: "long",
        year: "numeric",
        month: "long",
        day: "numeric",
      })
    : null;

  const handleRestore = async () => {
    setSubmitting(true);
    setError("");
    const res = isPendingDeletion
      ? await cancelAccountDeletion()
      : await reactivateMyAccount();
    if (!res.ok) {
      setError(res.error || "Unable to restore your account right now.");
      setSubmitting(false);
      return;
    }
    await loadSession();
    setSubmitting(false);
  };

  return (
    <PageShell className="min-h-screen flex items-center justify-center p-4">
      <Card variant={isPendingDeletion ? "danger" : "glass"} className="w-full max-w-lg">
        <CardContent className="p-6 space-y-5">
          <div className="space-y-2">
            <Badge variant={isPendingDeletion ? "destructive" : "warning"} size="sm">
              {isPendingDeletion ? "Scheduled for Deletion" : "Account Disabled"}
            </Badge>
            <h1 className="text-xl font-bold text-white">
              {isPendingDeletion
                ? "Your account is in a deletion cooldown"
                : "Your account is currently disabled"}
            </h1>
            <p className="text-sm text-zinc-300">
              {isPendingDeletion
                ? `Permanent deletion is scheduled for ${scheduledFor ?? "the end of your 14-day cooldown"}. Until that date, your household data is still intact and you can cancel deletion below.`
                : "Your profile, dependents, household contacts, and memberships are preserved while your account is paused."}
            </p>
          </div>

          {isPendingDeletion && (
            <Alert variant="destructive">
              Once permanent deletion completes, your personal and dependent data will be erased, all active memberships will be permanently voided, and returning will require creating a brand new account and purchasing a new membership.
            </Alert>
          )}

          {error && (
            <Alert variant="destructive" onDismiss={() => setError("")}>
              {error}
            </Alert>
          )}

          <div className="flex flex-col sm:flex-row gap-2.5 pt-1">
            <Button
              variant="primary"
              className="flex-1"
              loading={submitting}
              onClick={handleRestore}
            >
              {isPendingDeletion ? "Cancel Deletion & Restore Account" : "Reactivate My Account"}
            </Button>
            <Button
              variant="outline"
              disabled={submitting}
              onClick={() => void signOut()}
            >
              Sign out
            </Button>
          </div>
        </CardContent>
      </Card>
    </PageShell>
  );
}
