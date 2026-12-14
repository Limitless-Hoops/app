import { useState, type ReactNode } from "react";
import { Button, DropdownField, FormField } from "@lh/ui";
import {
  parsePersonKey,
  RELATIONSHIP_OPTIONS,
  type HouseholdPersonOption,
  type RelationshipDraft,
  type RelationshipType,
} from "@/lib/relationships";

interface CollapsibleSectionProps {
  title: string;
  badge?: string;
  defaultOpen?: boolean;
  children: ReactNode;
}

export function CollapsibleSection({
  title,
  badge,
  defaultOpen = false,
  children,
}: CollapsibleSectionProps) {
  const [isOpen, setIsOpen] = useState(defaultOpen);

  return (
    <div className="rounded-lg border border-white/[0.08] bg-white/[0.02]">
      <button
        type="button"
        aria-expanded={isOpen}
        onClick={() => setIsOpen((prev) => !prev)}
        className="w-full flex items-center justify-between gap-2 px-3 py-2 text-left text-xs font-medium text-zinc-200 hover:bg-white/[0.03] rounded-lg transition-colors cursor-pointer"
      >
        <span className="flex items-center gap-2">
          <span>{title}</span>
          {badge && (
            <span className="rounded-full bg-white/[0.08] px-2 py-0.5 text-[10px] font-medium text-zinc-400">
              {badge}
            </span>
          )}
        </span>
        <svg
          viewBox="0 0 16 16"
          fill="none"
          aria-hidden="true"
          className={`h-3.5 w-3.5 text-zinc-400 transition-transform duration-200 ${
            isOpen ? "rotate-180" : ""
          }`}
        >
          <path
            d="M4 6l4 4 4-4"
            stroke="currentColor"
            strokeWidth="1.5"
            strokeLinecap="round"
            strokeLinejoin="round"
          />
        </svg>
      </button>

      {isOpen && (
        <div className="px-3 pb-3 pt-1 border-t border-white/[0.06]">
          {children}
        </div>
      )}
    </div>
  );
}

interface RelationshipTypeSelectProps {
  relationship: RelationshipType | "";
  customLabel: string;
  onChange: (next: { relationship: RelationshipType | ""; customLabel: string }) => void;
  label?: string;
  showError?: boolean;
  compact?: boolean;
}

export function RelationshipTypeSelect({
  relationship,
  customLabel,
  onChange,
  label = "Relationship",
  showError = false,
  compact = false,
}: RelationshipTypeSelectProps) {
  const customMissing = showError && relationship === "other" && !customLabel.trim();

  return (
    <div
      className={
        relationship === "other"
          ? "grid grid-cols-1 sm:grid-cols-2 gap-2 items-start"
          : ""
      }
    >
      <DropdownField
        label={label}
        selectSize={compact ? "sm" : "default"}
        placeholder="Select relationship..."
        value={relationship}
        onValueChange={(nextVal) => {
          const nextRel = nextVal as RelationshipType | "";
          onChange({
            relationship: nextRel,
            customLabel: nextRel === "other" ? customLabel : "",
          });
        }}
        options={RELATIONSHIP_OPTIONS}
        error={showError && !relationship ? "Select a relationship" : undefined}
      />

      {relationship === "other" && (
        <FormField
          label="Specify"
          inputSize={compact ? "sm" : "default"}
          placeholder="e.g. Cousin, Godmother"
          value={customLabel}
          onChange={(e) => onChange({ relationship: "other", customLabel: e.target.value })}
          error={customMissing ? "Required" : undefined}
        />
      )}
    </div>
  );
}

interface RelationshipRowsEditorProps {
  mode: "contact-outgoing" | "player-incoming";
  subjectLabel: string;
  rows: RelationshipDraft[];
  onChange: (rows: RelationshipDraft[]) => void;
  people: HouseholdPersonOption[];
  showErrors?: boolean;
}

export function RelationshipRowsEditor({
  mode,
  subjectLabel,
  rows,
  onChange,
  people,
  showErrors = false,
}: RelationshipRowsEditorProps) {
  const addRow = () => {
    const firstPerson = people[0];
    if (!firstPerson) return;

    const newRow: RelationshipDraft =
      mode === "contact-outgoing"
        ? {
            localId: `${Date.now()}-${rows.length}`,
            fromType: "contact",
            fromId: "",
            toType: firstPerson.type,
            toId: firstPerson.id,
            relationship: "",
            customLabel: "",
          }
        : {
            localId: `${Date.now()}-${rows.length}`,
            fromType: firstPerson.type,
            fromId: firstPerson.id,
            toType: "player",
            toId: "",
            relationship: "parent_guardian",
            customLabel: "",
          };

    onChange([...rows, newRow]);
  };

  const updateRow = (index: number, patch: Partial<RelationshipDraft>) => {
    onChange(rows.map((r, i) => (i === index ? { ...r, ...patch } : r)));
  };

  const removeRow = (index: number) => {
    onChange(rows.filter((_, i) => i !== index));
  };

  return (
    <div className="space-y-2">
      <div className="flex items-center justify-between gap-2">
        <p className="text-[11px] text-zinc-400">
          {mode === "contact-outgoing"
            ? `Specify how ${subjectLabel} is related to dependents.`
            : `Specify how other household members are related to ${subjectLabel}.`}
        </p>
        {people.length > 0 && (
          <Button type="button" variant="outline" size="xs" onClick={addRow}>
            + Add
          </Button>
        )}
      </div>

      {rows.length === 0 ? (
        <p className="text-[11px] text-zinc-500">
          None added.{people.length > 0 ? " Click + Add to link someone." : ""}
        </p>
      ) : (
        <div className="space-y-2">
          {rows.map((row, idx) => {
            const selectedKey =
              mode === "contact-outgoing"
                ? row.toId
                  ? `${row.toType}:${row.toId}`
                  : ""
                : row.fromId
                ? `${row.fromType}:${row.fromId}`
                : "";

            const personSelectEl = (
              <DropdownField
                selectSize="sm"
                label={mode === "contact-outgoing" ? "Of" : "Household Member"}
                placeholder="Select person..."
                searchable={people.length > 6}
                value={selectedKey}
                onValueChange={(nextVal) => {
                  const parsed = parsePersonKey(nextVal);
                  if (!parsed) return;
                  if (mode === "contact-outgoing") {
                    updateRow(idx, { toType: parsed.type, toId: parsed.id });
                  } else {
                    updateRow(idx, { fromType: parsed.type, fromId: parsed.id });
                  }
                }}
                options={people.map((p) => ({
                  value: p.key,
                  label: p.label,
                  badge: p.roleLabel,
                }))}
              />
            );

            const relationshipSelectEl = (
              <RelationshipTypeSelect
                compact
                label={
                  mode === "contact-outgoing"
                    ? `${subjectLabel} is`
                    : `Is ${subjectLabel}'s`
                }
                relationship={row.relationship}
                customLabel={row.customLabel}
                showError={showErrors}
                onChange={(next) =>
                  updateRow(idx, {
                    relationship: next.relationship,
                    customLabel: next.customLabel,
                  })
                }
              />
            );

            return (
              <div
                key={row.localId}
                className="flex flex-col sm:flex-row sm:items-end gap-2 rounded-md border border-white/[0.06] bg-white/[0.02] p-2"
              >
                {mode === "contact-outgoing" ? (
                  <>
                    <div className="flex-1 min-w-0">{relationshipSelectEl}</div>
                    <div className="flex items-end gap-1.5 sm:w-52 shrink-0">
                      <div className="flex-1 min-w-0">{personSelectEl}</div>
                      <Button
                        type="button"
                        variant="ghost-danger"
                        size="xs"
                        aria-label="Remove relationship"
                        className="h-8 px-2 shrink-0"
                        onClick={() => removeRow(idx)}
                      >
                        &times;
                      </Button>
                    </div>
                  </>
                ) : (
                  <>
                    <div className="sm:w-52 shrink-0">{personSelectEl}</div>
                    <div className="flex flex-1 min-w-0 items-end gap-1.5">
                      <div className="flex-1 min-w-0">{relationshipSelectEl}</div>
                      <Button
                        type="button"
                        variant="ghost-danger"
                        size="xs"
                        aria-label="Remove relationship"
                        className="h-8 px-2 shrink-0"
                        onClick={() => removeRow(idx)}
                      >
                        &times;
                      </Button>
                    </div>
                  </>
                )}
              </div>
            );
          })}
        </div>
      )}
    </div>
  );
}
