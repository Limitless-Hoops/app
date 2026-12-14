import { useMemo, useState } from "react";
import { Alert, Button, Dialog, DropdownField, FormField, OtpInput } from "@lh/ui";
import { formatPhone, GENDER_OPTIONS, getDateOfBirthMax, normalizePhoneForAPI } from "@lh/ui/utils";
import { apiFetch, type Household, type HouseholdContact } from "@/lib/api";
import {
  buildHouseholdPeople,
  normalizeRelationshipValue,
  validateRelationshipRows,
  type RelationshipDraft,
} from "@/lib/relationships";
import { CollapsibleSection, RelationshipRowsEditor } from "./RelationshipModal";

export type GuardianContact = HouseholdContact;

interface GuardianFormModalProps {
  isOpen: boolean;
  onClose: () => void;
  household?: Household | null;
  contact?: HouseholdContact | null;
}

function GuardianFormModal({
  isOpen,
  onClose,
  household,
  contact,
}: GuardianFormModalProps) {
  const isEdit = Boolean(contact);
  const players = household?.players || [];

  const peopleExcludingSelf = useMemo(
    () =>
      buildHouseholdPeople(household).filter(
        (p) => p.type !== "user" && !(contact && p.type === "contact" && p.id === contact.id),
      ),
    [household, contact],
  );

  const initialRelationships: RelationshipDraft[] = useMemo(() => {
    if (!contact || !household?.relationships?.length) return [];
    return household.relationships
      .filter((r) => r.from_type === "contact" && r.from_id === contact.id)
      .map((r, idx) => {
        const normalized = normalizeRelationshipValue(r.relationship, r.custom_label);
        return {
          localId: r.id || `rel-${idx}`,
          fromType: "contact",
          fromId: contact.id,
          toType: r.to_type,
          toId: r.to_id,
          relationship: normalized.relationship,
          customLabel: normalized.customLabel,
        };
      });
  }, [contact, household]);

  const [firstName, setFirstName] = useState(contact?.first_name || "");
  const [lastName, setLastName] = useState(contact?.last_name || "");
  const [dob, setDob] = useState(contact?.dob || "");
  const [gender, setGender] = useState<string>(contact?.gender || "");
  const [phone, setPhone] = useState(contact?.phone ? formatPhone(contact.phone) : "");
  const [email, setEmail] = useState(contact?.email || "");
  const [receiveSMS, setReceiveSMS] = useState<boolean>(contact?.receive_sms ?? true);
  const [receiveEmail, setReceiveEmail] = useState<boolean>(contact?.receive_email ?? true);
  const [allowRecovery, setAllowRecovery] = useState<boolean>(contact?.allow_recovery ?? false);
  const [selectedPlayerIds, setSelectedPlayerIds] = useState<string[]>(
    contact?.player_ids || [],
  );
  const [relationships, setRelationships] = useState<RelationshipDraft[]>(initialRelationships);
  const [showErrors, setShowErrors] = useState(false);
  const [error, setError] = useState("");
  const [isSubmitting, setIsSubmitting] = useState(false);

  const togglePlayerSubscription = (playerId: string) => {
    setSelectedPlayerIds((prev) =>
      prev.includes(playerId) ? prev.filter((id) => id !== playerId) : [...prev, playerId],
    );
  };

  const handleSave = async () => {
    setShowErrors(true);
    setError("");

    if (!household?.id) {
      setError("Household context is missing. Please refresh.");
      return;
    }
    if (!firstName.trim() || !lastName.trim() || (gender !== "male" && gender !== "female")) {
      setError("First name, last name, and gender are required.");
      return;
    }
    if (!dob.trim()) {
      setError("Date of birth is required (contacts must be at least 17 years old).");
      return;
    }
    if (dob > getDateOfBirthMax(17)) {
      setError("Contacts must be at least 17 years old.");
      return;
    }

    const relError = validateRelationshipRows(relationships, { allowEmptyFromId: true });
    if (relError) {
      setError(relError);
      return;
    }

    setIsSubmitting(true);
    try {
      const endpoint = isEdit
        ? `/api/households/${household.id}/contacts/${contact!.id}`
        : `/api/households/${household.id}/contacts`;

      const res = await apiFetch(endpoint, {
        method: isEdit ? "PUT" : "POST",
        headers: {
          "Content-Type": "application/json",
        },
        body: JSON.stringify({
          first_name: firstName.trim(),
          last_name: lastName.trim(),
          dob,
          gender,
          phone: phone ? normalizePhoneForAPI(phone) : "",
          email: email.trim(),
          receive_sms: receiveSMS,
          receive_email: receiveEmail,
          allow_recovery: allowRecovery,
          player_ids: selectedPlayerIds,
          relationships: relationships.map((r) => ({
            from_type: "contact",
            from_id: contact?.id || "",
            to_type: r.toType,
            to_id: r.toId,
            relationship: r.relationship,
            custom_label: r.relationship === "other" ? r.customLabel.trim() : "",
          })),
        }),
      });

      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        throw new Error(data.error || `Failed to ${isEdit ? "update" : "add"} contact`);
      }

      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : `Failed to ${isEdit ? "update" : "add"} contact`);
    } finally {
      setIsSubmitting(false);
    }
  };

  const contactDisplayName =
    [firstName.trim(), lastName.trim()].filter(Boolean).join(" ") || "This contact";

  return (
    <Dialog
      isOpen={isOpen}
      onClose={onClose}
      size="lg"
      title={isEdit ? "Edit Contact" : "Add Contact"}
      description={
        isEdit
          ? "Update contact info, dependent alert subscriptions, and relationships."
          : "Add a trusted contact and choose which dependents they receive alerts for."
      }
    >
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault();
          void handleSave();
        }}
      >
        {error && <Alert variant="destructive">{error}</Alert>}

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
          <FormField
            inputSize="sm"
            label="First Name"
            value={firstName}
            onChange={(e) => setFirstName(e.target.value)}
            required
          />
          <FormField
            inputSize="sm"
            label="Last Name"
            value={lastName}
            onChange={(e) => setLastName(e.target.value)}
            required
          />
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
          <FormField
            inputSize="sm"
            label="Date of Birth"
            type="date"
            value={dob}
            max={getDateOfBirthMax(17)}
            onChange={(e) => setDob(e.target.value)}
            hint="Required to verify this contact is an adult (17+) authorized for alerts and emergencies."
            required
          />
          <DropdownField
            selectSize="sm"
            label="Gender"
            placeholder="Select..."
            value={gender}
            onValueChange={(nextVal) => setGender(nextVal)}
            options={GENDER_OPTIONS}
          />
        </div>

        <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
          <FormField
            inputSize="sm"
            label="Phone Number"
            labelExtra={
              isEdit && contact?.phone ? (
                <span className={`text-[10px] font-medium ${contact.phone_verified ? "text-emerald-400" : "text-amber-400"}`}>
                  {contact.phone_verified ? "Verified" : "Unverified"}
                </span>
              ) : undefined
            }
            type="tel"
            prefixText="+1"
            value={phone}
            onChange={(e) => setPhone(formatPhone(e.target.value))}
          />
          <FormField
            inputSize="sm"
            label="Email Address"
            type="email"
            value={email}
            onChange={(e) => setEmail(e.target.value)}
          />
        </div>

        {/* Compact Alert Channel + Dependent Pill Subscriptions */}
        <div className="rounded-lg border border-white/[0.08] bg-white/[0.02] p-2.5 space-y-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-xs font-medium text-zinc-200">Notification Alerts</span>
            <div className="flex items-center gap-1.5">
              <button
                type="button"
                aria-pressed={receiveSMS}
                onClick={() => setReceiveSMS((v) => !v)}
                className={`rounded-full px-2.5 py-0.5 text-[11px] font-medium border transition-colors cursor-pointer ${
                  receiveSMS
                    ? "border-(--lh-accent)/60 bg-(--lh-accent)/20 text-white"
                    : "border-white/[0.1] bg-white/[0.03] text-zinc-400 hover:text-zinc-200"
                }`}
              >
                {receiveSMS ? "✓ SMS" : "SMS"}
              </button>
              <button
                type="button"
                aria-pressed={receiveEmail}
                onClick={() => setReceiveEmail((v) => !v)}
                className={`rounded-full px-2.5 py-0.5 text-[11px] font-medium border transition-colors cursor-pointer ${
                  receiveEmail
                    ? "border-(--lh-accent)/60 bg-(--lh-accent)/20 text-white"
                    : "border-white/[0.1] bg-white/[0.03] text-zinc-400 hover:text-zinc-200"
                }`}
              >
                {receiveEmail ? "✓ Email" : "Email"}
              </button>
            </div>
          </div>

          {players.length > 0 && (
            <div className="flex flex-wrap items-center gap-1.5 pt-1.5 border-t border-white/[0.06]">
              <span className="text-[11px] text-zinc-400 mr-1">Alerts for:</span>
              {players.map((p) => {
                const selected = selectedPlayerIds.includes(p.id);
                return (
                  <button
                    key={p.id}
                    type="button"
                    aria-pressed={selected}
                    onClick={() => togglePlayerSubscription(p.id)}
                    className={`rounded-full px-2.5 py-0.5 text-[11px] font-medium border transition-colors cursor-pointer ${
                      selected
                        ? "border-emerald-500/50 bg-emerald-500/15 text-emerald-300"
                        : "border-white/[0.1] bg-white/[0.03] text-zinc-400 hover:text-zinc-200"
                    }`}
                  >
                    {selected ? "✓ " : "+ "}
                    {p.first_name} {p.last_name}
                  </button>
                );
              })}
            </div>
          )}

          <div className="pt-2 border-t border-white/[0.06]">
            <label className="flex items-start gap-2.5 cursor-pointer">
              <input
                type="checkbox"
                checked={allowRecovery}
                onChange={(e) => setAllowRecovery(e.target.checked)}
                className="mt-0.5 accent-(--lh-accent)"
              />
              <div>
                <p className="text-xs font-medium text-zinc-200">
                  Allow this contact to help recover my account
                </p>
                <p className="text-[11px] text-zinc-400">
                  If you lose access to all sign-in methods, a recovery code can be sent to their saved email or verified
                  phone (still requires your date of birth).
                </p>
              </div>
            </label>
          </div>
        </div>

        <CollapsibleSection
          title="Household Relationships"
          badge={relationships.length > 0 ? `${relationships.length}` : "Optional"}
          defaultOpen={relationships.length > 0}
        >
          <RelationshipRowsEditor
            mode="contact-outgoing"
            subjectLabel={contactDisplayName}
            rows={relationships}
            onChange={setRelationships}
            people={peopleExcludingSelf}
            showErrors={showErrors}
          />
        </CollapsibleSection>

        <div className="pt-1 flex justify-end gap-2">
          <Button type="button" variant="ghost" size="sm" onClick={onClose} disabled={isSubmitting}>
            Cancel
          </Button>
          <Button type="submit" size="sm" loading={isSubmitting} disabled={isSubmitting}>
            {isSubmitting
              ? isEdit
                ? "Saving..."
                : "Adding..."
              : isEdit
              ? "Save changes"
              : "Add contact"}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

export function AddGuardianModal({
  isOpen,
  onClose,
  household,
}: {
  isOpen: boolean;
  onClose: () => void;
  household?: Household | null;
}) {
  if (!isOpen) return null;
  return <GuardianFormModal isOpen={isOpen} onClose={onClose} household={household} />;
}

export function EditGuardianModal({
  isOpen,
  onClose,
  household,
  contact,
}: {
  isOpen: boolean;
  onClose: () => void;
  household?: Household | null;
  contact: HouseholdContact | null;
}) {
  if (!isOpen || !contact) return null;
  return (
    <GuardianFormModal
      key={contact.id}
      isOpen={isOpen}
      onClose={onClose}
      household={household}
      contact={contact}
    />
  );
}

interface RemoveGuardianModalProps {
  isOpen: boolean;
  onClose: () => void;
  householdId?: string;
  contact: HouseholdContact | null;
}

export function RemoveGuardianModal({
  isOpen,
  onClose,
  householdId,
  contact,
}: RemoveGuardianModalProps) {
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [error, setError] = useState("");

  const handleRemove = async () => {
    if (!contact || !householdId) return;
    setIsSubmitting(true);
    setError("");
    try {
      const res = await apiFetch(`/api/households/${householdId}/contacts/${contact.id}`, {
        method: "DELETE",
      });
      if (!res.ok) {
        const data = await res.json().catch(() => ({}));
        throw new Error(data.error || "Failed to remove contact");
      }
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to remove contact");
    } finally {
      setIsSubmitting(false);
    }
  };

  return (
    <Dialog
      isOpen={isOpen}
      onClose={onClose}
      title="Remove Contact"
      description={`Are you sure you want to remove ${contact ? `${contact.first_name} ${contact.last_name}` : "this contact"} and their household relationships?`}
    >
      <div className="space-y-3">
        {error && <Alert variant="destructive">{error}</Alert>}
        <div className="pt-2 flex justify-end gap-2.5">
          <Button type="button" variant="ghost" onClick={onClose} disabled={isSubmitting}>
            Cancel
          </Button>
          <Button variant="destructive" onClick={handleRemove} loading={isSubmitting} disabled={isSubmitting}>
            {isSubmitting ? "Removing..." : "Remove"}
          </Button>
        </div>
      </div>
    </Dialog>
  );
}

interface VerifyHouseholdContactPhoneModalProps {
  isOpen: boolean;
  onClose: () => void;
  householdId?: string;
  contact: HouseholdContact | null;
}

export function VerifyHouseholdContactPhoneModal({
  isOpen,
  onClose,
  householdId,
  contact,
}: VerifyHouseholdContactPhoneModalProps) {
  if (!isOpen || !contact) return null;
  return (
    <VerifyHouseholdContactPhoneContent
      key={contact.id}
      isOpen={isOpen}
      onClose={onClose}
      householdId={householdId}
      contact={contact}
    />
  );
}

function VerifyHouseholdContactPhoneContent({
  isOpen,
  onClose,
  householdId,
  contact,
}: {
  isOpen: boolean;
  onClose: () => void;
  householdId?: string;
  contact: HouseholdContact;
}) {
  const [codeSent, setCodeSent] = useState(false);
  const [code, setCode] = useState("");
  const [devCode, setDevCode] = useState("");
  const [error, setError] = useState("");
  const [isSending, setIsSending] = useState(false);
  const [isVerifying, setIsVerifying] = useState(false);

  const handleSendCode = async () => {
    if (!householdId) return;
    setIsSending(true);
    setError("");
    try {
      const res = await apiFetch(
        `/api/households/${householdId}/contacts/${contact.id}/phone/send-verification`,
        { method: "POST" },
      );
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        throw new Error(data.error || "Failed to send verification code");
      }
      setCodeSent(true);
      if (data.dev_sms_code) {
        setDevCode(data.dev_sms_code);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to send verification code");
    } finally {
      setIsSending(false);
    }
  };

  const handleVerify = async () => {
    if (!householdId || code.length !== 6) return;
    setIsVerifying(true);
    setError("");
    try {
      const res = await apiFetch(
        `/api/households/${householdId}/contacts/${contact.id}/phone/verify`,
        {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ code }),
        },
      );
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        throw new Error(data.error || "Invalid or expired verification code");
      }
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to verify phone");
    } finally {
      setIsVerifying(false);
    }
  };

  return (
    <Dialog
      isOpen={isOpen}
      onClose={onClose}
      title="Verify Contact Phone"
      description={`Verify ${contact.first_name} ${contact.last_name}'s phone (${contact.phone ? formatPhone(contact.phone) : ""}) so they can be selected as an emergency contact.`}
    >
      <form
        className="space-y-3.5"
        onSubmit={(e) => {
          e.preventDefault();
          if (codeSent) {
            void handleVerify();
          } else {
            void handleSendCode();
          }
        }}
      >
        {error && <Alert variant="destructive">{error}</Alert>}
        {devCode && (
          <Alert variant="info">
            Dev SMS preview code: <span className="font-mono font-semibold">{devCode}</span>
          </Alert>
        )}

        {!codeSent ? (
          <div className="pt-1 flex justify-end gap-2">
            <Button type="button" variant="ghost" size="sm" onClick={onClose} disabled={isSending}>
              Cancel
            </Button>
            <Button type="submit" size="sm" loading={isSending} disabled={isSending}>
              {isSending ? "Sending..." : "Send verification code"}
            </Button>
          </div>
        ) : (
          <>
            <div className="space-y-1.5">
              <p className="text-xs text-zinc-300">Enter the 6-digit SMS code:</p>
              <OtpInput value={code} onChange={setCode} disabled={isVerifying} />
            </div>
            <div className="pt-1 flex items-center justify-between gap-2">
              <Button
                type="button"
                variant="ghost"
                size="xs"
                onClick={() => void handleSendCode()}
                disabled={isSending || isVerifying}
              >
                {isSending ? "Sending..." : "Resend code"}
              </Button>
              <div className="flex gap-2">
                <Button type="button" variant="ghost" size="sm" onClick={onClose} disabled={isVerifying}>
                  Cancel
                </Button>
                <Button
                  type="submit"
                  size="sm"
                  loading={isVerifying}
                  disabled={isVerifying || code.length !== 6}
                >
                  {isVerifying ? "Verifying..." : "Verify phone"}
                </Button>
              </div>
            </div>
          </>
        )}
      </form>
    </Dialog>
  );
}
