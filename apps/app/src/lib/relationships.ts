import type { Household, PersonRelationship } from "./api";

export type RelationshipType =
  | "parent_guardian"
  | "grandparent"
  | "aunt_uncle"
  | "sibling"
  | "other";

export type PersonNodeType = "user" | "player" | "contact";

export interface HouseholdPersonOption {
  key: string; // e.g. "user:123", "player:456", "contact:789"
  type: PersonNodeType;
  id: string;
  label: string;
  roleLabel: string;
}

export interface RelationshipDraft {
  localId: string;
  fromType: PersonNodeType;
  fromId: string;
  toType: PersonNodeType;
  toId: string;
  relationship: RelationshipType | "";
  customLabel: string;
}

export const RELATIONSHIP_OPTIONS: { value: RelationshipType; label: string }[] = [
  { value: "parent_guardian", label: "Parent/Guardian" },
  { value: "grandparent", label: "Grandparent" },
  { value: "aunt_uncle", label: "Aunt/Uncle" },
  { value: "sibling", label: "Sibling" },
  { value: "other", label: "Other (fill in)" },
];

export function formatRelationshipLabel(
  relationship?: string,
  customLabel?: string,
): string {
  switch (relationship) {
    case "parent_guardian":
      return "Parent/Guardian";
    case "grandparent":
      return "Grandparent";
    case "aunt_uncle":
      return "Aunt/Uncle";
    case "sibling":
      return "Sibling";
    case "other":
      return customLabel?.trim() || "Other";
    default:
      return customLabel?.trim() || relationship?.trim() || "";
  }
}

export function normalizeRelationshipValue(
  relationship?: string,
  customLabel?: string,
): { relationship: RelationshipType | ""; customLabel: string } {
  const rel = (relationship || "").trim().toLowerCase();
  if (
    rel === "parent_guardian" ||
    rel === "grandparent" ||
    rel === "aunt_uncle" ||
    rel === "sibling" ||
    rel === "other"
  ) {
    return {
      relationship: rel,
      customLabel: rel === "other" ? (customLabel || "").trim() : "",
    };
  }
  if (!rel && !customLabel) {
    return { relationship: "", customLabel: "" };
  }
  return {
    relationship: "other",
    customLabel: (customLabel || relationship || "").trim(),
  };
}

export function buildHouseholdPeople(household?: Household | null): HouseholdPersonOption[] {
  if (!household) return [];
  const people: HouseholdPersonOption[] = [];

  if (household.owner?.id) {
    const ownerName =
      [household.owner.first_name, household.owner.last_name].filter(Boolean).join(" ").trim() ||
      "Account Owner";
    people.push({
      key: `user:${household.owner.id}`,
      type: "user",
      id: household.owner.id,
      label: ownerName,
      roleLabel: "Account Owner",
    });
  }

  for (const player of household.players || []) {
    const name = `${player.first_name} ${player.last_name}`.trim() || "Dependent";
    people.push({
      key: `player:${player.id}`,
      type: "player",
      id: player.id,
      label: name,
      roleLabel: "Dependent",
    });
  }

  for (const contact of household.contacts || []) {
    const name = `${contact.first_name} ${contact.last_name}`.trim() || "Contact";
    people.push({
      key: `contact:${contact.id}`,
      type: "contact",
      id: contact.id,
      label: name,
      roleLabel: "Contact",
    });
  }

  return people;
}

export function parsePersonKey(key: string): { type: PersonNodeType; id: string } | null {
  const idx = key.indexOf(":");
  if (idx <= 0) return null;
  const type = key.slice(0, idx) as PersonNodeType;
  const id = key.slice(idx + 1);
  if ((type !== "user" && type !== "player" && type !== "contact") || !id) {
    return null;
  }
  return { type, id };
}

export function resolveHouseholdPerson(
  people: HouseholdPersonOption[],
  type: string,
  id: string,
): HouseholdPersonOption | undefined {
  return people.find((p) => p.type === type && p.id === id);
}

export function getRelationshipsForPerson(
  relationships: PersonRelationship[] | undefined,
  type: PersonNodeType,
  id: string,
): PersonRelationship[] {
  if (!relationships?.length || !id) return [];
  return relationships.filter(
    (r) => (r.from_type === type && r.from_id === id) || (r.to_type === type && r.to_id === id),
  );
}

export function isAllowedRelationshipPair(
  fromType: PersonNodeType,
  toType: PersonNodeType,
): boolean {
  return !(
    (fromType === "user" && toType === "contact") ||
    (fromType === "contact" && toType === "user")
  );
}

export function validateRelationshipRows(
  rows: RelationshipDraft[],
  options: { allowEmptyFromId?: boolean; allowEmptyToId?: boolean } = {},
): string | null {
  for (const row of rows) {
    if (!row.relationship) {
      return "Please select a relationship type for every added relationship row.";
    }
    if (row.relationship === "other" && !row.customLabel.trim()) {
      return "Please fill in the custom relationship description when 'Other (fill in)' is selected.";
    }
    if (!row.fromType || (!row.fromId && !options.allowEmptyFromId)) {
      return "Please choose who this relationship is from.";
    }
    if (!row.toType || (!row.toId && !options.allowEmptyToId)) {
      return "Please choose who this relationship is for.";
    }
    if (row.fromType === row.toType && row.fromId && row.toId && row.fromId === row.toId) {
      return "A person cannot have a relationship with themselves.";
    }
    if (!isAllowedRelationshipPair(row.fromType, row.toType)) {
      return "Relationships between account owners and contacts are not supported.";
    }
  }
  return null;
}

export interface EmergencyContactCandidate {
  key: string;
  contactType: "user" | "contact";
  contactId: string;
  label: string;
  roleLabel: string;
  phone: string;
  isVerified: boolean;
}

export function buildEmergencyContactCandidates(
  household?: Household | null,
): EmergencyContactCandidate[] {
  if (!household) return [];
  const candidates: EmergencyContactCandidate[] = [];

  if (household.owner?.id) {
    const owner = household.owner;
    const ownerId = household.owner.id;
    const verifiedPhone =
      owner.phones?.find((p) => p.is_primary && p.is_verified) ||
      owner.phones?.find((p) => p.is_verified);
    const displayPhone = verifiedPhone?.phone || owner.phones?.[0]?.phone || "";
    const ownerName =
      [owner.first_name, owner.last_name].filter(Boolean).join(" ").trim() || "Account Owner";

    candidates.push({
      key: `user:${ownerId}`,
      contactType: "user",
      contactId: ownerId,
      label: ownerName,
      roleLabel: "Account Owner",
      phone: displayPhone,
      isVerified: Boolean(verifiedPhone && displayPhone),
    });
  }

  for (const contact of household.contacts || []) {
    const name = `${contact.first_name} ${contact.last_name}`.trim() || "Contact";
    const phone = contact.phone || "";
    candidates.push({
      key: `contact:${contact.id}`,
      contactType: "contact",
      contactId: contact.id,
      label: name,
      roleLabel: "Contact",
      phone,
      isVerified: Boolean(phone && contact.phone_verified),
    });
  }

  return candidates;
}

function ageOnDate(dob: Date, ref: Date): number {
  let age = ref.getUTCFullYear() - dob.getUTCFullYear();
  const refMonth = ref.getUTCMonth();
  const dobMonth = dob.getUTCMonth();
  if (refMonth < dobMonth || (refMonth === dobMonth && ref.getUTCDate() < dob.getUTCDate())) {
    age -= 1;
  }
  return age;
}

export function validateGraduationYear(gradYearRaw: string): string | null {
  const gradStr = gradYearRaw.trim();
  if (!gradStr) return null;
  if (!/^\d{4}$/.test(gradStr)) {
    return "Graduation year must be a valid 4-digit year.";
  }

  const gradYear = Number(gradStr);
  const currentYear = new Date().getFullYear();
  const maxYear = currentYear + 20;

  if (gradYear > maxYear) {
    return `Graduation year cannot be more than 20 years in the future (${maxYear}).`;
  }
  if (gradYear < 1900) {
    return "Graduation year must be a valid recent or upcoming year.";
  }
  return null;
}

export function getGraduationYearWarning(gradYearRaw: string, dobRaw: string): string | null {
  const gradStr = gradYearRaw.trim();
  if (!/^\d{4}$/.test(gradStr)) return null;

  const gradYear = Number(gradStr);
  const now = new Date();
  const currentYear = now.getFullYear();
  if (gradYear > currentYear + 20) return null;

  const dobStr = dobRaw.trim();
  if (!dobStr) {
    if (gradYear < currentYear) {
      return "This graduation year is in the past — double-check unless the player is 18+ or has already graduated.";
    }
    return null;
  }

  const dob = new Date(`${dobStr}T00:00:00Z`);
  if (Number.isNaN(dob.getTime())) {
    return gradYear < currentYear ? "This graduation year is in the past — please verify." : null;
  }

  const nowUTC = new Date(Date.UTC(now.getFullYear(), now.getMonth(), now.getDate()));
  const currentAge = ageOnDate(dob, nowUTC);
  if (gradYear < currentYear && currentAge < 18) {
    return "This graduation year is in the past for a player under 18 — please verify it is intentional.";
  }

  const ageAtGrad = ageOnDate(dob, new Date(Date.UTC(gradYear, 5, 1)));
  if (ageAtGrad < 16) {
    return `At graduation in ${gradYear}, this player would be ${ageAtGrad} — please double-check the year or date of birth.`;
  }
  if (ageAtGrad > 19) {
    return `At graduation in ${gradYear}, this player would be ${ageAtGrad} — please double-check the year or date of birth.`;
  }

  return null;
}
