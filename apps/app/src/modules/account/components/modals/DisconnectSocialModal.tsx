import { useState } from "react";
import { Alert, Dialog, Button } from "@lh/ui";
import { apiFetch, disconnectConnection } from "@/lib/api";

interface DisconnectSocialModalProps {
  isOpen: boolean;
  onClose: () => void;
  connectionId?: string;
  provider: string; // e.g. 'google'
  accountLabel?: string;
  onSuccess?: () => void;
}

export function DisconnectSocialModal({
  isOpen,
  onClose,
  connectionId,
  provider,
  accountLabel,
  onSuccess,
}: DisconnectSocialModalProps) {
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState("");

  const handleDisconnect = async () => {
    setIsSubmitting(true);
    setErrorMsg("");

    try {
      if (connectionId) {
        const result = await disconnectConnection(connectionId);
        if (!result.ok) {
          throw new Error(result.error || "Failed to disconnect account");
        }
      } else {
        const res = await apiFetch(`/api/users/me/providers/${encodeURIComponent(provider)}/disconnect`, {
          method: "POST",
        });
        if (!res.ok) {
          const data = await res.json().catch(() => ({}));
          throw new Error(data.error || "Failed to sync provider disconnection with server");
        }
      }

      onSuccess?.();
      onClose();
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to disconnect provider");
    } finally {
      setIsSubmitting(false);
    }
  };

  const providerName = provider ? provider.charAt(0).toUpperCase() + provider.slice(1) : "";

  return (
    <Dialog
      isOpen={isOpen}
      onClose={onClose}
      variant="danger"
      title={`Disconnect ${providerName}?`}
      description={
        accountLabel
          ? `Are you sure you want to unlink ${accountLabel} (${providerName})?`
          : `Are you sure you want to unlink your ${providerName} account?`
      }
    >
      <div className="space-y-3.5 text-xs sm:text-sm text-zinc-300">
        <p>
          You will no longer be able to use this <strong>{providerName}</strong> connection to sign in or use connected features.
        </p>

        <Alert variant="warning">
          <strong>Security Recommendation:</strong> We recommend keeping multiple verified login methods connected so you never lose access to your account.
        </Alert>

        <p className="text-xs text-zinc-500">
          Note: Your primary email and phone remain on file, so you can always sign in with your primary email even after disconnecting {providerName}.
        </p>
      </div>

      {errorMsg && (
        <Alert variant="destructive" className="mt-4">
          {errorMsg}
        </Alert>
      )}
      <div className="mt-5 flex justify-end gap-2.5">
        <Button variant="ghost" onClick={onClose} disabled={isSubmitting}>
          Cancel
        </Button>
        <Button variant="destructive" loading={isSubmitting} onClick={handleDisconnect} disabled={isSubmitting}>
          {isSubmitting ? "Disconnecting..." : "Disconnect"}
        </Button>
      </div>
    </Dialog>
  );
}
