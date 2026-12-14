import { useMemo, useState } from "react";
import { Alert, Button, CustomTooltip, Dialog, Dropdown, DropdownField, FormField } from "@lh/ui";
import { GENDER_OPTIONS, getDateOfBirthMax, formatPhone, normalizePhoneForAPI } from "@lh/ui/utils";
import { apiFetch, type Household, type HouseholdPlayer } from "@/lib/api";
import {
  buildEmergencyContactCandidates,
  buildHouseholdPeople,
  getGraduationYearWarning,
  normalizeRelationshipValue,
  parsePersonKey,
  validateGraduationYear,
  validateRelationshipRows,
  type RelationshipDraft,
  type RelationshipType,
} from "@/lib/relationships";
import {
  CollapsibleSection,
  RelationshipRowsEditor,
  RelationshipTypeSelect,
} from "./RelationshipModal";

interface PlayerFormModalProps {
  isOpen: boolean;
  onClose: () => void;
  household?: Household | null;
  householdId?: string;
  player?: HouseholdPlayer | null;
}

function PlayerFormModal({
  isOpen,
  onClose,
  household,
  householdId,
  player,
}: PlayerFormModalProps) {
  const isEdit = Boolean(player);
  const resolvedHouseholdId = household?.id || householdId;

  const peopleExcludingSelf = useMemo(
    () =>
      buildHouseholdPeople(household).filter(
        (p) =>
          !(player && p.type === "player" && p.id === player.id) &&
          (isEdit || p.type !== "user"),
      ),
    [household, player, isEdit],
  );

  const initialRelationships: RelationshipDraft[] = useMemo(() => {
    if (player && household?.relationships?.length) {
      return household.relationships
        .filter((r) => r.to_type === "player" && r.to_id === player.id)
        .map((r, idx) => {
          const normalized = normalizeRelationshipValue(r.relationship, r.custom_label);
          return {
            localId: r.id || `rel-${idx}`,
            fromType: r.from_type,
            fromId: r.from_id,
            toType: "player",
            toId: player.id,
            relationship: normalized.relationship,
            customLabel: normalized.customLabel,
          };
        });
    }
    return [];
  }, [player, household]);

  const emergencyCandidates = useMemo(
    () => buildEmergencyContactCandidates(household),
    [household],
  );
  const verifiedEmergencyCandidates = useMemo(
    () => emergencyCandidates.filter((c) => c.isVerified),
    [emergencyCandidates],
  );

  const initialEmergencyKeys: string[] = useMemo(() => {
    if (player?.emergency_contacts?.length) {
      return [...player.emergency_contacts]
        .sort((a, b) => a.priority - b.priority)
        .map((e) => `${e.contact_type}:${e.contact_id}`);
    }
    if (!player && verifiedEmergencyCandidates.length > 0) {
      return [verifiedEmergencyCandidates[0].key];
    }
    return [];
  }, [player, verifiedEmergencyCandidates]);

  const [firstName, setFirstName] = useState(player?.first_name || "");
  const [lastName, setLastName] = useState(player?.last_name || "");
  const [dob, setDob] = useState(player?.dob || "");
  const [gender, setGender] = useState<string>(player?.gender || "");
  const [graduationYear, setGraduationYear] = useState(player?.graduation_year || "");
  const [email, setEmail] = useState(player?.email || "");
  const [phone, setPhone] = useState(player?.phone ? formatPhone(player.phone) : "");
  const [ownerRelationship, setOwnerRelationship] = useState<RelationshipType | "">("");
  const [ownerCustomLabel, setOwnerCustomLabel] = useState("");
  const [emergencyKeys, setEmergencyKeys] = useState<string[]>(initialEmergencyKeys);
  const [relationships, setRelationships] = useState<RelationshipDraft[]>(initialRelationships);
  const [showErrors, setShowErrors] = useState(false);
  const [error, setError] = useState("");
  const [isSubmitting, setIsSubmitting] = useState(false);

  const addEmergencySlot = () => {
    if (emergencyKeys.length >= 3) return;
    const nextCandidate = verifiedEmergencyCandidates.find((c) => !emergencyKeys.includes(c.key));
    if (!nextCandidate) return;
    setEmergencyKeys((prev) => [...prev, nextCandidate.key]);
  };

  const updateEmergencySlot = (index: number, key: string) => {
    setEmergencyKeys((prev) => prev.map((existing, i) => (i === index ? key : existing)));
  };

  const moveEmergencySlot = (index: number, direction: -1 | 1) => {
    const target = index + direction;
    if (target < 0 || target >= emergencyKeys.length) return;
    setEmergencyKeys((prev) => {
      const copy = [...prev];
      [copy[index], copy[target]] = [copy[target], copy[index]];
      return copy;
    });
  };

  const removeEmergencySlot = (index: number) => {
    if (emergencyKeys.length <= 1) return;
    setEmergencyKeys((prev) => prev.filter((_, i) => i !== index));
  };

  const handleSave = async () => {
    setShowErrors(true);
    setError("");

    if (!resolvedHouseholdId) {
      setError("Household context is missing. Please refresh.");
      return;
    }
    if (!firstName.trim() || !lastName.trim() || (gender !== "male" && gender !== "female")) {
      setError("First name, last name, and gender are required.");
      return;
    }

    const gradError = validateGraduationYear(graduationYear);
    if (gradError) {
      setError(gradError);
      return;
    }
    if (!isEdit) {
      if (!ownerRelationship) {
        setError("Please select the account owner's relationship to this dependent.");
        return;
      }
      if (ownerRelationship === "other" && !ownerCustomLabel.trim()) {
        setError("Please specify the account owner's relationship when 'Other (fill in)' is selected.");
        return;
      }
    }

    if (emergencyKeys.length === 0 || emergencyKeys.length > 3) {
      setError("Please select 1 to 3 emergency contacts with verified phone numbers.");
      return;
    }
    const parsedEmergency = emergencyKeys
      .map((k, idx) => {
        const parsed = parsePersonKey(k);
        if (!parsed || (parsed.type !== "user" && parsed.type !== "contact")) return null;
        return {
          contact_type: parsed.type,
          contact_id: parsed.id,
          priority: idx + 1,
        };
      })
      .filter((x): x is { contact_type: "user" | "contact"; contact_id: string; priority: number } => x !== null);

    if (parsedEmergency.length !== emergencyKeys.length) {
      setError("All emergency contacts must be valid contacts on the account.");
      return;
    }

    const relError = validateRelationshipRows(relationships, { allowEmptyToId: true });
    if (relError) {
      setError(relError);
      return;
    }

    const ownerRelationshipPayload =
      !isEdit && ownerRelationship
        ? [
            {
              from_type: "user" as const,
              from_id: household?.owner?.id || "",
              to_type: "player" as const,
              to_id: "",
              relationship: ownerRelationship,
              custom_label: ownerRelationship === "other" ? ownerCustomLabel.trim() : "",
            },
          ]
        : [];

    setIsSubmitting(true);
    try {
      const endpoint = isEdit
        ? `/api/households/${resolvedHouseholdId}/players/${player!.id}`
        : `/api/households/${resolvedHouseholdId}/players`;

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
          graduation_year: graduationYear.trim(),
          email: email.trim(),
          phone: phone ? normalizePhoneForAPI(phone) : "",
          emergency_contacts: parsedEmergency,
          relationships: [
            ...ownerRelationshipPayload,
            ...relationships.map((r) => ({
              from_type: r.fromType,
              from_id: r.fromId,
              to_type: "player",
              to_id: player?.id || "",
              relationship: r.relationship,
              custom_label: r.relationship === "other" ? r.customLabel.trim() : "",
            })),
          ],
        }),
      });

      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        throw new Error(data.error || `Failed to ${isEdit ? "update" : "add"} player`);
      }

      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : `Failed to ${isEdit ? "update" : "add"} player`);
    } finally {
      setIsSubmitting(false);
    }
  };

  const playerDisplayName =
    [firstName.trim(), lastName.trim()].filter(Boolean).join(" ") || "this dependent";
  const hasPlayerContact = Boolean(email.trim() || phone.trim());
  const gradYearWarning = useMemo(
    () => getGraduationYearWarning(graduationYear, dob),
    [graduationYear, dob],
  );

  return (
    <Dialog
      isOpen={isOpen}
      onClose={onClose}
      size="lg"
      title={isEdit ? "Edit Dependent" : "Add Dependent"}
      description={
        isEdit
          ? "Update your dependent's profile, graduation year, and relationships."
          : "Add a dependent to your household to register them for events."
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

        <div className="grid grid-cols-1 sm:grid-cols-3 gap-2.5">
          <FormField
            inputSize="sm"
            label="Date of Birth"
            type="date"
            value={dob}
            max={getDateOfBirthMax(0)}
            onChange={(e) => setDob(e.target.value)}
          />
          <DropdownField
            selectSize="sm"
            label="Gender"
            placeholder="Select..."
            value={gender}
            onValueChange={(nextVal) => setGender(nextVal)}
            options={GENDER_OPTIONS}
          />
          <FormField
            inputSize="sm"
            label="Grad Year"
            labelExtra={
              <CustomTooltip content="Expected high school graduation year (up to 20 years ahead; past years allowed for 18+).">
                <span className="text-[11px] text-zinc-500 hover:text-zinc-300 cursor-help">?</span>
              </CustomTooltip>
            }
            type="number"
            inputMode="numeric"
            placeholder={`e.g. ${new Date().getFullYear() + 6}`}
            min={new Date().getFullYear() - 15}
            max={new Date().getFullYear() + 20}
            value={graduationYear}
            onChange={(e) => setGraduationYear(e.target.value)}
          />
        </div>

        {gradYearWarning && (
          <Alert variant="warning">{gradYearWarning}</Alert>
        )}

        {!isEdit && (
          <RelationshipTypeSelect
            compact
            label={
              household?.owner?.first_name
                ? `${household.owner.first_name} (Account Owner) is ${playerDisplayName}'s`
                : `You (Account Owner) are ${playerDisplayName}'s`
            }
            relationship={ownerRelationship}
            customLabel={ownerCustomLabel}
            showError={showErrors}
            onChange={(next) => {
              setOwnerRelationship(next.relationship);
              setOwnerCustomLabel(next.customLabel);
            }}
          />
        )}

        {/* Mandatory 1–3 Prioritized Emergency Contacts */}
        <div className="rounded-lg border border-white/[0.08] bg-white/[0.02] p-2.5 space-y-2">
          <div className="flex items-center justify-between gap-2">
            <div>
              <p className="text-xs font-medium text-zinc-200">
                Emergency Contacts <span className="text-[11px] font-normal text-zinc-400">(1–3, priority order)</span>
              </p>
            </div>
            {emergencyKeys.length < 3 && verifiedEmergencyCandidates.length > emergencyKeys.length && (
              <Button type="button" variant="outline" size="xs" onClick={addEmergencySlot}>
                + Add (#{emergencyKeys.length + 1})
              </Button>
            )}
          </div>

          {verifiedEmergencyCandidates.length === 0 ? (
            <Alert variant="warning">
              At least one emergency contact with a verified phone number is required. Verify your account phone in Login &amp; Security or verify a contact&apos;s phone first.
            </Alert>
          ) : (
            <div className="space-y-1.5">
              {emergencyKeys.map((selectedKey, idx) => {
                const availableOptions = verifiedEmergencyCandidates.filter(
                  (c) => c.key === selectedKey || !emergencyKeys.includes(c.key),
                );
                return (
                  <div key={`${idx}-${selectedKey}`} className="flex items-center gap-1.5">
                    <span className="w-6 shrink-0 text-center rounded bg-white/[0.07] py-1 text-[11px] font-semibold text-zinc-300">
                      #{idx + 1}
                    </span>
                    <div className="flex-1 min-w-0">
                      <Dropdown
                        selectSize="sm"
                        aria-label={`Emergency contact priority ${idx + 1}`}
                        placeholder="Select verified contact..."
                        value={selectedKey}
                        onValueChange={(nextVal) => updateEmergencySlot(idx, nextVal)}
                        options={availableOptions.map((c) => ({
                          value: c.key,
                          label: c.label,
                          description: formatPhone(c.phone),
                          badge: c.roleLabel,
                        }))}
                      />
                    </div>
                    {emergencyKeys.length > 1 && (
                      <>
                        <Button
                          type="button"
                          variant="ghost"
                          size="xs"
                          aria-label="Move up"
                          disabled={idx === 0}
                          className="h-8 px-1.5"
                          onClick={() => moveEmergencySlot(idx, -1)}
                        >
                          &uarr;
                        </Button>
                        <Button
                          type="button"
                          variant="ghost"
                          size="xs"
                          aria-label="Move down"
                          disabled={idx === emergencyKeys.length - 1}
                          className="h-8 px-1.5"
                          onClick={() => moveEmergencySlot(idx, 1)}
                        >
                          &darr;
                        </Button>
                      </>
                    )}
                    <Button
                      type="button"
                      variant="ghost-danger"
                      size="xs"
                      aria-label="Remove emergency contact"
                      disabled={emergencyKeys.length <= 1}
                      className="h-8 px-2 shrink-0"
                      onClick={() => removeEmergencySlot(idx)}
                    >
                      &times;
                    </Button>
                  </div>
                );
              })}
            </div>
          )}

          {emergencyCandidates.some((c) => !c.isVerified) && (
            <p className="text-[11px] text-zinc-500">
              Contacts without a verified phone number must be verified before they can be selected.
            </p>
          )}
        </div>

        <CollapsibleSection
          title="Player Email & Phone"
          badge={hasPlayerContact ? "Added" : "Optional"}
          defaultOpen={hasPlayerContact}
        >
          <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5 pt-1">
            <FormField
              inputSize="sm"
              label="Email Address"
              type="email"
              placeholder="Player receives own alerts"
              value={email}
              onChange={(e) => setEmail(e.target.value)}
            />
            <FormField
              inputSize="sm"
              label="Phone Number"
              type="tel"
              prefixText="+1"
              value={phone}
              onChange={(e) => setPhone(formatPhone(e.target.value))}
            />
          </div>
        </CollapsibleSection>

        <CollapsibleSection
          title={isEdit ? "Household Relationships" : "Additional Relationships"}
          badge={relationships.length > 0 ? `${relationships.length}` : "Optional"}
          defaultOpen={relationships.length > 0}
        >
          <RelationshipRowsEditor
            mode="player-incoming"
            subjectLabel={playerDisplayName}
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
              : "Add dependent"}
          </Button>
        </div>
      </form>
    </Dialog>
  );
}

export function AddPlayerModal({
  isOpen,
  onClose,
  household,
  householdId,
}: {
  isOpen: boolean;
  onClose: () => void;
  household?: Household | null;
  householdId?: string;
}) {
  if (!isOpen) return null;
  return (
    <PlayerFormModal
      isOpen={isOpen}
      onClose={onClose}
      household={household}
      householdId={householdId}
    />
  );
}

export function EditPlayerModal({
  isOpen,
  onClose,
  household,
  householdId,
  player,
}: {
  isOpen: boolean;
  onClose: () => void;
  household?: Household | null;
  householdId?: string;
  player: HouseholdPlayer | null;
}) {
  if (!isOpen || !player) return null;
  return (
    <PlayerFormModal
      key={player.id}
      isOpen={isOpen}
      onClose={onClose}
      household={household}
      householdId={householdId}
      player={player}
    />
  );
}

interface RemovePlayerModalProps {
  isOpen: boolean;
  onClose: () => void;
  householdId?: string;
  player: HouseholdPlayer | null;
}

export function RemovePlayerModal({ isOpen, onClose, householdId, player }: RemovePlayerModalProps) {
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [error, setError] = useState("");

  const handleRemove = async () => {
    if (!householdId || !player) return;
    setIsSubmitting(true);
    setError("");
    try {
      const res = await apiFetch(`/api/households/${householdId}/players/${player.id}`, {
        method: "DELETE",
      });
      if (!res.ok) {
        const data = await res.json().catch(() => ({}));
        throw new Error(data.error || "Failed to remove player");
      }
      onClose();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to remove player");
    } finally {
      setIsSubmitting(false);
    }
  };

  return (
    <Dialog
      isOpen={isOpen}
      onClose={onClose}
      title="Remove Dependent"
      description={`Are you sure you want to remove ${player ? `${player.first_name} ${player.last_name}` : "this dependent"} from your household? This action cannot be undone.`}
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
