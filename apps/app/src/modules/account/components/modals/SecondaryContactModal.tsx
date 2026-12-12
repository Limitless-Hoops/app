import { useState } from "react";
import { Alert, Button, Checkbox, Dialog } from "@lh/ui";
import { acceptConnectionContact, dismissOAuthLinkResult, type LinkResult } from "@/lib/api";

interface SecondaryContactModalProps {
  isOpen: boolean;
  linkResult: LinkResult | null;
  onClose: () => void;
  onSuccess: () => void;
}

export function SecondaryContactModal({
  isOpen,
  linkResult,
  onClose,
  onSuccess,
}: SecondaryContactModalProps) {
  if (!linkResult) return null;
  return (
    <SecondaryContactModalInner
      key={`${linkResult.connection.id}:${linkResult.link_code ?? ""}`}
      isOpen={isOpen}
      linkResult={linkResult}
      onClose={onClose}
      onSuccess={onSuccess}
    />
  );
}

function SecondaryContactModalInner({
  isOpen,
  linkResult,
  onClose,
  onSuccess,
}: {
  isOpen: boolean;
  linkResult: LinkResult;
  onClose: () => void;
  onSuccess: () => void;
}) {
  const [addEmail, setAddEmail] = useState(true);
  const [addPhone, setAddPhone] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState("");

  const { connection, suggested_email, suggested_email_verified, suggested_phone, link_code } = linkResult;
  const providerLabel =
    connection.provider.charAt(0).toUpperCase() + connection.provider.slice(1);

  const handleDismiss = async () => {
    await dismissOAuthLinkResult(link_code);
    onClose();
  };

  const handleConfirm = async () => {
    const wantsEmail = Boolean(suggested_email && addEmail);
    const wantsPhone = Boolean(suggested_phone && addPhone);
    if (!wantsEmail && !wantsPhone) {
      await handleDismiss();
      return;
    }

    setSubmitting(true);
    setErrorMsg("");
    const res = await acceptConnectionContact(connection.id, {
      add_email: wantsEmail,
      add_phone: wantsPhone,
      link_code,
    });
    setSubmitting(false);

    if (!res.ok) {
      setErrorMsg(res.error || "Could not add secondary contact");
      return;
    }

    onSuccess();
    onClose();
  };

  return (
    <Dialog
      isOpen={isOpen}
      onClose={handleDismiss}
      title={`${providerLabel} Connected`}
      description={`Would you like to save the contact information from ${providerLabel} as a secondary contact on your Limitless Hoops account?`}
    >
      <div className="space-y-3 text-xs sm:text-sm text-zinc-300">
        {suggested_email && (
          <Checkbox
            variant="card"
            checked={addEmail}
            onChange={(e) => setAddEmail(e.target.checked)}
            label={`Add ${suggested_email} as a secondary email`}
            description={
              suggested_email_verified
                ? "Verified by provider — ready for account notifications."
                : "Will be added as unverified until you confirm it."
            }
          />
        )}

        {suggested_phone && (
          <Checkbox
            variant="card"
            checked={addPhone}
            onChange={(e) => setAddPhone(e.target.checked)}
            label={`Add ${suggested_phone} as a secondary phone`}
            description="Added as a secondary contact number on your profile."
          />
        )}

        <p className="text-xs text-zinc-500">
          Your primary email and phone remain unchanged. Adding a secondary contact here does not prevent that email or phone from being used as the primary login on a separate Limitless Hoops account.
        </p>

        {errorMsg && <Alert variant="destructive">{errorMsg}</Alert>}
      </div>

      <div className="mt-5 flex justify-end gap-2.5">
        <Button variant="ghost" onClick={handleDismiss} disabled={submitting}>
          Skip
        </Button>
        <Button loading={submitting} onClick={handleConfirm} disabled={submitting || (!addEmail && !addPhone)}>
          {submitting ? "Saving..." : "Add secondary contact"}
        </Button>
      </div>
    </Dialog>
  );
}
