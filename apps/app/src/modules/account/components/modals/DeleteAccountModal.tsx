import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { Alert, Dialog, Button, FormField } from "@lh/ui";
import { scheduleAccountDeletion } from "@/lib/api";
import { useAuth } from "@/modules/auth/contexts/auth-context";

interface DeleteAccountModalProps {
  isOpen: boolean;
  onClose: () => void;
}

export function DeleteAccountModal({ isOpen, onClose }: DeleteAccountModalProps) {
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

  const handleDelete = async () => {
    setSubmitting(true);
    setError("");
    const res = await scheduleAccountDeletion(confirmText.trim());
    if (!res.ok) {
      setError(res.error || "Failed to schedule account deletion.");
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
      variant="danger"
      title="Delete Account (14-Day Cooldown)"
      description="Your account will be locked immediately and permanently deleted in 14 days unless you sign back in to cancel."
    >
      <div className="space-y-4">
        <Alert variant="destructive">
          <div className="space-y-1.5 text-xs">
            <p className="font-semibold text-red-200">
              Deleting your account permanently voids all memberships:
            </p>
            <ul className="list-disc pl-4 space-y-1">
              <li>
                <strong>14-day cooldown:</strong> You are signed out everywhere right away. If you change your mind, sign back in within 14 days to cancel deletion.
              </li>
              <li>
                <strong>Memberships voided permanently:</strong> Once deletion completes, all active memberships are voided with no refunds and <strong>cannot be recovered</strong>. To rejoin later, you must create a brand new account and purchase a new membership.
              </li>
              <li>
                If you only want to pause access or stop billing,{" "}
                <button
                  type="button"
                  className="font-bold underline cursor-pointer hover:text-white"
                  onClick={() => {
                    handleClose();
                    navigate("/account?tab=billing");
                  }}
                >
                  cancel your subscription
                </button>{" "}
                or disable your account instead.
              </li>
            </ul>
          </div>
        </Alert>

        {error && (
          <Alert variant="destructive" onDismiss={() => setError("")}>
            {error}
          </Alert>
        )}

        <FormField
          label='Type "DELETE" to confirm'
          value={confirmText}
          onChange={(e) => setConfirmText(e.target.value)}
          placeholder="DELETE"
          disabled={submitting}
        />

        <div className="pt-2 flex justify-end gap-2.5">
          <Button variant="ghost" onClick={handleClose} disabled={submitting}>
            Keep account
          </Button>
          <Button
            variant="destructive"
            onClick={handleDelete}
            loading={submitting}
            disabled={confirmText.trim() !== "DELETE"}
          >
            Schedule permanent deletion
          </Button>
        </div>
      </div>
    </Dialog>
  );
}
