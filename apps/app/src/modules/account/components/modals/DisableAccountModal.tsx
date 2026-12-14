import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { Alert, Button, Dialog, FormField } from "@lh/ui";
import { disableMyAccount } from "@/lib/api";
import { useAuth } from "@/modules/auth/contexts/auth-context";

interface DisableAccountModalProps {
  isOpen: boolean;
  onClose: () => void;
}

export function DisableAccountModal({ isOpen, onClose }: DisableAccountModalProps) {
  const navigate = useNavigate();
  const { signOut } = useAuth();
  const [confirmText, setConfirmText] = useState("");
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState("");

  const handleClose = () => {
    if (submitting) return;
    setConfirmText("");
    setError("");
    onClose();
  };

  const handleDisable = async () => {
    setSubmitting(true);
    setError("");
    const res = await disableMyAccount(confirmText.trim());
    if (!res.ok) {
      setError(res.error || "Failed to disable account.");
      setSubmitting(false);
      return;
    }
    await signOut();
    onClose();
    navigate("/login", { replace: true });
  };

  return (
    <Dialog
      isOpen={isOpen}
      onClose={handleClose}
      title="Disable Account"
      description="Temporarily pause your account without losing your household data or memberships. Sign back in anytime to reactivate."
    >
      <div className="space-y-4">
        <div className="rounded-lg border border-amber-500/25 bg-amber-950/20 p-3.5 text-xs text-zinc-300 space-y-1.5">
          <p className="font-semibold text-amber-300">What happens when you disable your account:</p>
          <ul className="list-disc pl-4 space-y-1 text-zinc-400">
            <li>You are signed out everywhere until you sign back in to reactivate.</li>
            <li>Your profile, dependents, household contacts, and existing memberships remain preserved.</li>
            <li>
              Disabling does <span className="text-zinc-200 font-medium">not</span> cancel recurring billing —{" "}
              <button
                type="button"
                className="font-semibold text-white underline cursor-pointer"
                onClick={() => {
                  handleClose();
                  navigate("/account?tab=billing");
                }}
              >
                manage Subscription &amp; Billing
              </button>{" "}
              separately if you want to stop renewals.
            </li>
          </ul>
        </div>

        {error && (
          <Alert variant="destructive" onDismiss={() => setError("")}>
            {error}
          </Alert>
        )}

        <FormField
          label='Type "DISABLE" to confirm'
          value={confirmText}
          onChange={(e) => setConfirmText(e.target.value)}
          placeholder="DISABLE"
          disabled={submitting}
        />

        <div className="pt-2 flex justify-end gap-2.5">
          <Button variant="ghost" onClick={handleClose} disabled={submitting}>
            Keep account active
          </Button>
          <Button
            variant="warning"
            onClick={handleDisable}
            loading={submitting}
            disabled={confirmText.trim() !== "DISABLE"}
          >
            Disable account
          </Button>
        </div>
      </div>
    </Dialog>
  );
}
