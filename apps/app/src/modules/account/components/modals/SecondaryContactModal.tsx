import { useState } from "react";
import { Alert, Button, Checkbox, Dialog, DropdownField } from "@lh/ui";
import { acceptConnectionContact, dismissOAuthLinkResult, type AuthUserContact, type LinkResult } from "@/lib/api";

interface SecondaryContactModalProps {
  isOpen: boolean;
  linkResult: LinkResult | null;
  existingEmails?: AuthUserContact[];
  existingPhones?: AuthUserContact[];
  onClose: () => void;
  onSuccess: () => void;
}

export function SecondaryContactModal({
  isOpen,
  linkResult,
  existingEmails = [],
  existingPhones = [],
  onClose,
  onSuccess,
}: SecondaryContactModalProps) {
  if (!linkResult) return null;
  return (
    <SecondaryContactModalInner
      key={`${linkResult.connection.id}:${linkResult.link_code ?? ""}`}
      isOpen={isOpen}
      linkResult={linkResult}
      existingEmails={existingEmails}
      existingPhones={existingPhones}
      onClose={onClose}
      onSuccess={onSuccess}
    />
  );
}

function SecondaryContactModalInner({
  isOpen,
  linkResult,
  existingEmails,
  existingPhones,
  onClose,
  onSuccess,
}: {
  isOpen: boolean;
  linkResult: LinkResult;
  existingEmails: AuthUserContact[];
  existingPhones: AuthUserContact[];
  onClose: () => void;
  onSuccess: () => void;
}) {
  const emailLimitReached = Boolean(linkResult.email_limit_reached || existingEmails.length >= 2);
  const phoneLimitReached = Boolean(linkResult.phone_limit_reached || existingPhones.length >= 2);

  const secondaryEmails = existingEmails.filter((e) => !e.is_primary && e.email);
  const secondaryPhones = existingPhones.filter((p) => !p.is_primary && p.phone);

  const [addEmail, setAddEmail] = useState(!emailLimitReached);
  const [addPhone, setAddPhone] = useState(!phoneLimitReached);
  const [replaceEmailId, setReplaceEmailId] = useState(secondaryEmails[0]?.id || "");
  const [replacePhoneId, setReplacePhoneId] = useState(secondaryPhones[0]?.id || "");
  const [submitting, setSubmitting] = useState(false);
  const [errorMsg, setErrorMsg] = useState("");

  const { connection, suggested_email, suggested_email_verified, suggested_phone, link_code } = linkResult;
  const providerLabel =
    connection.provider.charAt(0).toUpperCase() + connection.provider.slice(1);

  const handleDismiss = async () => {
    await dismissOAuthLinkResult(link_code);
    onClose();
  };

  const wantsEmail = Boolean(suggested_email && addEmail && (!emailLimitReached || replaceEmailId));
  const wantsPhone = Boolean(suggested_phone && addPhone && (!phoneLimitReached || replacePhoneId));

  const handleConfirm = async () => {
    if (!wantsEmail && !wantsPhone) {
      await handleDismiss();
      return;
    }

    setSubmitting(true);
    setErrorMsg("");
    const res = await acceptConnectionContact(connection.id, {
      add_email: wantsEmail,
      add_phone: wantsPhone,
      replace_email_id: emailLimitReached && wantsEmail ? replaceEmailId : undefined,
      replace_phone_id: phoneLimitReached && wantsPhone ? replacePhoneId : undefined,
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
          <div className="space-y-2">
            {emailLimitReached && (
              <Alert variant="warning">
                You already have the maximum of 2 emails on your account.{" "}
                {secondaryEmails.length > 0
                  ? "Check below if you want to replace a secondary email, or skip to keep your current emails."
                  : "Skip to keep your current emails."}
              </Alert>
            )}
            <Checkbox
              variant="card"
              checked={addEmail}
              disabled={emailLimitReached && secondaryEmails.length === 0}
              onChange={(e) => setAddEmail(e.target.checked)}
              label={
                emailLimitReached
                  ? `Replace a secondary email with ${suggested_email}`
                  : `Add ${suggested_email} as a secondary email`
              }
              description={
                suggested_email_verified
                  ? "Verified by provider — ready for account notifications."
                  : "Will be added as unverified until you confirm it."
              }
            />
            {emailLimitReached && addEmail && secondaryEmails.length > 0 && (
              <DropdownField
                selectSize="sm"
                label="Secondary email to replace"
                value={replaceEmailId}
                onValueChange={setReplaceEmailId}
                options={secondaryEmails.map((em) => ({
                  value: em.id,
                  label: em.email || "",
                }))}
              />
            )}
          </div>
        )}

        {suggested_phone && (
          <div className="space-y-2">
            {phoneLimitReached && (
              <Alert variant="warning">
                You already have the maximum of 2 phone numbers on your account.{" "}
                {secondaryPhones.length > 0
                  ? "Check below if you want to replace a secondary phone, or skip to keep your current numbers."
                  : "Skip to keep your current phone numbers."}
              </Alert>
            )}
            <Checkbox
              variant="card"
              checked={addPhone}
              disabled={phoneLimitReached && secondaryPhones.length === 0}
              onChange={(e) => setAddPhone(e.target.checked)}
              label={
                phoneLimitReached
                  ? `Replace a secondary phone with ${suggested_phone}`
                  : `Add ${suggested_phone} as a secondary phone`
              }
              description="Added as a secondary contact number on your profile."
            />
            {phoneLimitReached && addPhone && secondaryPhones.length > 0 && (
              <DropdownField
                selectSize="sm"
                label="Secondary phone to replace"
                value={replacePhoneId}
                onValueChange={setReplacePhoneId}
                options={secondaryPhones.map((ph) => ({
                  value: ph.id,
                  label: ph.phone || "",
                }))}
              />
            )}
          </div>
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
        <Button loading={submitting} onClick={handleConfirm} disabled={submitting || (!wantsEmail && !wantsPhone)}>
          {submitting
            ? "Saving..."
            : (emailLimitReached && wantsEmail) || (phoneLimitReached && wantsPhone)
            ? "Replace secondary contact"
            : "Add secondary contact"}
        </Button>
      </div>
    </Dialog>
  );
}
