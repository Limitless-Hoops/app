import { useState, useEffect, useCallback, useMemo } from "react";
import DashboardLayout from "@/modules/dashboard/components/DashboardLayout";
import {
  Alert,
  BackButton,
  Badge,
  Button,
  Card,
  CardContent,
  CustomTooltip,
  DropdownField,
  EmptyState,
  FormField,
  Input,
  ListCard,
  Pagination,
  SearchBar,
  Skeleton,
  Switch,
  Tabs,
} from "@lh/ui";
import { formatPhone, GENDER_OPTIONS, normalizePhoneForAPI, isValidName, getDateOfBirthMax, isValidEmail, isValidPhone } from "@lh/ui/utils";
import { useNavigate, useSearchParams } from "react-router-dom";
import {
  apiFetch,
  dismissOAuthLinkResult,
  exportMyDataPDF,
  fetchAuthConfig,
  fetchMyConnections,
  fetchMySessions,
  fetchNotificationEventsPage,
  fetchOAuthLinkResult,
  fetchOAuthProviders,
  fetchRecoveryCodesStatus,
  navigateExternal,
  regenerateRecoveryCodes,
  revokeOtherSessions,
  revokeSession,
  startProviderConnection,
  type ConnectedAccount,
  type Household,
  type HouseholdContact,
  type HouseholdPlayer,
  type LinkResult,
  type NotificationEventRecord,
  type OAuthProviderId,
  type OAuthProviderInfo,
  type RecoveryCodesStatus,
  type SessionActivityItem,
} from "@/lib/api";
import {
  buildEmergencyContactCandidates,
  buildHouseholdPeople,
  formatRelationshipLabel,
  getRelationshipsForPerson,
  resolveHouseholdPerson,
} from "@/lib/relationships";
import { useAuth } from "@/modules/auth/contexts/auth-context";
import { useNotificationCenter } from "@/modules/notifications/notification-center-context";
import { useAccountSettingsSearch } from "@/modules/account/hooks/useAccountSettingsSearch";
import { AccountRecommendationsSection } from "@/modules/account/components/AccountRecommendationsSection";
import { OAuthProviderIcon } from "@/modules/auth/components/OAuthProviderIcon";

import { DisconnectSocialModal } from "@/modules/account/components/modals/DisconnectSocialModal";
import { DisableAccountModal } from "@/modules/account/components/modals/DisableAccountModal";
import { SecondaryContactModal } from "@/modules/account/components/modals/SecondaryContactModal";
import { VerifyContactModal } from "@/modules/account/components/modals/VerifyContactModal";
import {
  AddGuardianModal,
  EditGuardianModal,
  RemoveGuardianModal,
  VerifyHouseholdContactPhoneModal,
} from "@/modules/account/components/modals/GuardianModals";
import { RecoveryCodesModal } from "@/modules/account/components/modals/RecoveryCodesModal";
import { AddPlayerModal, EditPlayerModal, RemovePlayerModal } from "@/modules/account/components/modals/PlayerModals";
import { DeleteAccountModal } from "@/modules/account/components/modals/DeleteAccountModal";
import { StripeMockModal } from "@/modules/account/components/modals/StripeMockModal";

// ─── Constants ───────────────────────────────────────────────────────────────

const TABS = [
  { id: "personal", label: "Personal Information" },
  { id: "security", label: "Login & Security" },
  { id: "household", label: "Household & Contacts" },
  { id: "notifications", label: "Notifications" },
  { id: "activity", label: "Your Activity" },
  { id: "billing", label: "Subscription & Billing" },
  { id: "advanced", label: "Advanced" },
];

// ─── Types ────────────────────────────────────────────────────────────────────

interface UserEmail {
  id: string;
  email: string;
  is_primary: boolean;
  is_verified: boolean;
  source_provider: string; // 'manual' | 'google' | 'facebook'
  label?: string;
}

interface UserPhone {
  id: string;
  phone: string;
  is_primary: boolean;
  is_verified: boolean;
  label?: string;
}

const PROVIDER_LIST: Array<{ id: OAuthProviderId; label: string }> = [
  { id: "facebook", label: "Facebook" },
  { id: "x", label: "X" },
  { id: "apple", label: "Apple" },
  { id: "google", label: "Google" },
];

const CAPABILITY_LABELS: Record<string, string> = {
  sign_in: "Sign-In",
  email_send: "One-Tap Email",
  social_post: "Social Share",
  calendar_sync: "Calendar",
};

function ProviderIconBadge({ provider }: { provider: OAuthProviderId }) {
  return (
    <div className="bg-white p-1 rounded-full flex items-center justify-center w-7 h-7 shrink-0 text-black">
      <OAuthProviderIcon provider={provider} className="h-4 w-4" />
    </div>
  );
}

interface NotificationPreference {
  id: string;
  target_type: "email" | "phone" | "contact_email" | "contact_phone";
  target_id: string;
  category: "billing" | "events" | "announcements" | "security";
  enabled: boolean;
  // Joined fields from backend
  contact_name?: string;
  contact_value?: string;
  is_primary?: boolean;
}

// ─── Tabs ─────────────────────────────────────────────────────────────────────

function PersonalInfoTab({ household }: { household: Household | null }) {
  const { refreshHousehold } = useAuth();
  const primaryUser = household?.owner;

  const [firstName, setFirstName] = useState(primaryUser?.first_name || "");
  const [lastName, setLastName] = useState(primaryUser?.last_name || "");
  const [dob, setDob] = useState(primaryUser?.dob || "");
  const [gender, setGender] = useState<string>(primaryUser?.gender || "");
  const [isSaving, setIsSaving] = useState(false);
  const [saveSuccess, setSaveSuccess] = useState(false);
  const [errorMsg, setErrorMsg] = useState("");
  
  // Form state initializes from the household owner (the route guard
  // guarantees a household before this page mounts) and keeps the values
  // the user just saved — no sync effect needed.

  const firstNameError = firstName && !isValidName(firstName) ? "Name can only contain letters, spaces, hyphens, and apostrophes." : undefined;
  const lastNameError = lastName && !isValidName(lastName) ? "Name can only contain letters, spaces, hyphens, and apostrophes." : undefined;

  const handleSave = async () => {
    if (firstNameError || lastNameError || !firstName || !lastName || !dob || (gender !== "male" && gender !== "female")) {
      return;
    }
    
    setIsSaving(true);
    setErrorMsg("");
    setSaveSuccess(false);

    try {
      const res = await apiFetch("/api/users/me", {
        method: "PUT",
        body: JSON.stringify({
          first_name: firstName,
          last_name: lastName,
          dob: dob,
          gender,
        }),
      });

      if (!res.ok) {
        const data = await res.json();
        throw new Error(data.error || "Failed to save changes");
      }

      setSaveSuccess(true);
      await refreshHousehold();
      
      // Hide success message after 3 seconds
      setTimeout(() => setSaveSuccess(false), 3000);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to save changes");
    } finally {
      setIsSaving(false);
    }
  };

  return (
    <Card data-setting-id="personal-info" variant="glass">
      <CardContent className="p-5 space-y-5">
        <div>
          <h2 className="text-base sm:text-lg font-semibold text-white mb-0.5">Personal Information</h2>
          <p className="text-xs sm:text-sm text-zinc-400">Manage your basic profile details.</p>
        </div>

        {errorMsg && <Alert variant="destructive">{errorMsg}</Alert>}

        {saveSuccess && <Alert variant="success">Changes saved successfully!</Alert>}

        <div className="grid gap-4 sm:grid-cols-2">
          <FormField
            label="First Name"
            value={firstName}
            error={firstNameError}
            onChange={(e) => setFirstName(e.target.value)}
          />
          <FormField
            label="Last Name"
            value={lastName}
            error={lastNameError}
            onChange={(e) => setLastName(e.target.value)}
          />
        </div>

        <div className="grid gap-4 sm:grid-cols-2">
          <FormField
            label="Date of Birth"
            type="date"
            value={dob}
            max={getDateOfBirthMax(18)}
            onChange={(e) => setDob(e.target.value)}
            hint="Used to verify you are 18 or older to manage your dependents."
          />
          <DropdownField
            label="Gender"
            placeholder="Select gender..."
            value={gender}
            onValueChange={(nextVal) => setGender(nextVal)}
            options={GENDER_OPTIONS}
          />
        </div>

        <div className="pt-2 flex justify-end">
          <Button
            loading={isSaving}
            onClick={handleSave}
            disabled={isSaving || !!firstNameError || !!lastNameError || !firstName || !lastName || !dob || (gender !== "male" && gender !== "female")}
          >
            {isSaving ? "Saving..." : "Save changes"}
          </Button>
        </div>
      </CardContent>
    </Card>
  );
}

// ─── SecurityTab ──────────────────────────────────────────────────────────────

function SecurityTab({
  linkCode,
  onClearLinkCode,
}: {
  linkCode: string | null;
  onClearLinkCode: () => void;
}) {
  const { session, loadSession } = useAuth();
  const { refreshNotifications } = useNotificationCenter();
  // Contact list state

  const [emails, setEmails] = useState<UserEmail[]>([]);
  const [editingEmailId, setEditingEmailId] = useState<string | null>(null);
  const [editEmailValue, setEditEmailValue] = useState("");
  const [phones, setPhones] = useState<UserPhone[]>([]);
  const [editingPhoneId, setEditingPhoneId] = useState<string | null>(null);
  const [editPhoneValue, setEditPhoneValue] = useState("");
  const [contactsLoading, setContactsLoading] = useState(false);
  const [contactActionError, setContactActionError] = useState("");

  // Add-email form state
  const [showAddEmail, setShowAddEmail] = useState(false);
  const [newEmail, setNewEmail] = useState("");
  const [addEmailLoading, setAddEmailLoading] = useState(false);
  const [addEmailError, setAddEmailError] = useState("");

  // Add-phone form state
  const [showAddPhone, setShowAddPhone] = useState(false);
  const [newPhone, setNewPhone] = useState("");
  const [addPhoneLoading, setAddPhoneLoading] = useState(false);
  const [addPhoneError, setAddPhoneError] = useState("");

  // Connected accounts & provider metadata
  const [connections, setConnections] = useState<ConnectedAccount[]>([]);
  const [providerCatalog, setProviderCatalog] = useState<OAuthProviderInfo[]>([]);
  const [phoneLoginEnabled, setPhoneLoginEnabled] = useState(true);
  const [connectingProvider, setConnectingProvider] = useState<string | null>(null);
  const [pendingLinkResult, setPendingLinkResult] = useState<LinkResult | null>(null);

  // Recovery codes state
  const [recoveryStatus, setRecoveryStatus] = useState<RecoveryCodesStatus | null>(null);
  const [generatedCodes, setGeneratedCodes] = useState<string[] | null>(null);
  const [regenLoading, setRegenLoading] = useState(false);

  // Disconnect modal state
  const [isDisconnectOpen, setIsDisconnectOpen] = useState(false);
  const [disconnectTarget, setDisconnectTarget] = useState<{
    id?: string;
    provider: string;
    label?: string;
  } | null>(null);

  // Verify modal state
  const [verifyContact, setVerifyContact] = useState<{
    id: string;
    value: string;
    type: "emails" | "phones";
    helperText?: string;
    devCode?: string;
  } | null>(null);

  // ── Fetch contacts & connected accounts ──
  const fetchContacts = useCallback(async () => {
    if (!session?.access_token) return;
    try {
      const [emailRes, phoneRes, conns, providers, authCfg, recStatus] = await Promise.all([
        apiFetch("/api/users/me/emails"),
        apiFetch("/api/users/me/phones"),
        fetchMyConnections(),
        fetchOAuthProviders(),
        fetchAuthConfig(),
        fetchRecoveryCodesStatus(),
      ]);
      if (emailRes.ok) setEmails(await emailRes.json());
      if (phoneRes.ok) setPhones(await phoneRes.json());
      setConnections(conns);
      if (providers.length > 0) setProviderCatalog(providers);
      setPhoneLoginEnabled(authCfg.phone_login_enabled);
      setRecoveryStatus(recStatus);
    } catch (err) {
      console.error("Failed to fetch contacts:", err);
    }
  }, [session?.access_token]);

  useEffect(() => {
    const init = async () => {
      setContactsLoading(true);
      await fetchContacts();
      setContactsLoading(false);
    };
    init();
  }, [fetchContacts]);

  useEffect(() => {
    if (!linkCode || !session?.access_token) return;
    let active = true;
    fetchOAuthLinkResult(linkCode).then((res) => {
      if (!active) return;
      onClearLinkCode();
      fetchContacts();
      loadSession();
      void refreshNotifications();
      if (res.ok) {
        if (res.data.suggested_email || res.data.suggested_phone) {
          setPendingLinkResult(res.data);
        } else {
          dismissOAuthLinkResult(res.data.link_code ?? linkCode);
        }
      }
    });
    return () => {
      active = false;
    };
  }, [linkCode, session?.access_token, onClearLinkCode, fetchContacts, loadSession, refreshNotifications]);

  // ── Email actions ──
  const handleSetPrimaryEmail = async (id: string) => {
    setContactActionError("");
    const res = await apiFetch(`/api/users/me/emails/${id}/set-primary`, {
      method: "PUT",
    });
    if (res.ok) {
      setEmails((prev) => prev.map((e) => ({ ...e, is_primary: e.id === id })));
      await loadSession();
      void refreshNotifications();
    } else {
      const data = await res.json().catch(() => ({}));
      setContactActionError(data.error || "Failed to update primary email.");
    }
  };

  const handleSaveEmailEdit = async (id: string) => {
    const trimmed = editEmailValue.trim();
    if (!trimmed) return;
    setContactActionError("");
    if (!isValidEmail(trimmed)) {
      setContactActionError("Please enter a valid email address.");
      return;
    }
    try {
      const res = await apiFetch(`/api/users/me/emails/${id}`, {
        method: "PUT",
        body: JSON.stringify({ value: trimmed }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setContactActionError(data.error || "Failed to update email address.");
        return;
      }
      setEditingEmailId(null);
      await fetchContacts();
      await loadSession();
      if (data.id && (data.verification_required || !data.is_verified)) {
        setVerifyContact({
          id: data.id,
          value: data.pending_value || data.email || trimmed,
          type: "emails",
          helperText: data.verification_required
            ? "Verify this new email address to apply the change. Your current email stays active until verified."
            : undefined,
        });
      }
    } catch (err) {
      console.error(err);
      setContactActionError("A network error occurred while saving your email.");
    }
  };

  const handleSavePhoneEdit = async (id: string) => {
    const trimmed = editPhoneValue.trim();
    if (!trimmed) return;
    setContactActionError("");
    if (!isValidPhone(trimmed)) {
      setContactActionError("Please enter a valid 10-digit phone number.");
      return;
    }
    try {
      const normalized = normalizePhoneForAPI(trimmed);
      const res = await apiFetch(`/api/users/me/phones/${id}`, {
        method: "PUT",
        body: JSON.stringify({ value: normalized }),
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        setContactActionError(data.error || "Failed to update phone number.");
        return;
      }
      setEditingPhoneId(null);
      await fetchContacts();
      await loadSession();
      if (data.id && (data.verification_required || !data.is_verified)) {
        setVerifyContact({
          id: data.id,
          value: data.pending_value || data.phone || normalized,
          type: "phones",
          helperText: data.verification_required
            ? "Verify this new phone number to apply the change. Your current phone stays active until verified."
            : undefined,
          devCode: typeof data.dev_sms_code === "string" ? data.dev_sms_code : undefined,
        });
      }
    } catch (err) {
      console.error(err);
      setContactActionError("A network error occurred while saving your phone number.");
    }
  };
  const handleRemoveEmail = async (id: string) => {
    setContactActionError("");
    const res = await apiFetch(`/api/users/me/emails/${id}`, {
      method: "DELETE",
    });
    if (res.ok) {
      setEmails((prev) => prev.filter((e) => e.id !== id));
    } else {
      const data = await res.json().catch(() => ({}));
      setContactActionError(data.error || "Failed to remove email address.");
    }
  };

  const handleAddEmail = async () => {
    if (!newEmail) return;
    setAddEmailLoading(true);
    setAddEmailError("");
    try {
      const res = await apiFetch("/api/users/me/emails", {
        method: "POST",
        body: JSON.stringify({ email: newEmail }),
      });
      if (res.ok) {
        const data = await res.json();
        setShowAddEmail(false);
        await fetchContacts(); // Refresh list immediately
        
        // Auto-open modal for the newly added email
        if (data.email?.id) {
          setVerifyContact({ id: data.email.id, value: newEmail, type: "emails" });
        }
        setNewEmail("");
      } else {
        const data = await res.json();
        setAddEmailError(data.error || "Failed to add email.");
      }
    } catch (err) {
      console.error("Failed to add email:", err);
      setAddEmailError("A network error occurred. Please try again.");
    } finally {
      setAddEmailLoading(false);
    }
  };

  // ── Phone actions ──
  const handleSetPrimaryPhone = async (id: string) => {
    setContactActionError("");
    const res = await apiFetch(`/api/users/me/phones/${id}/set-primary`, {
      method: "PUT",
    });
    if (res.ok) {
      setPhones((prev) => prev.map((p) => ({ ...p, is_primary: p.id === id })));
      void refreshNotifications();
    } else {
      const data = await res.json().catch(() => ({}));
      setContactActionError(data.error || "Failed to update primary phone.");
    }
  };

  const handleConnectProvider = async (providerId: string, capabilities: string[] = ["sign_in"]) => {
    setContactActionError("");
    setConnectingProvider(providerId);
    const res = await startProviderConnection(providerId, capabilities);
    if (!res.ok) {
      setConnectingProvider(null);
      setContactActionError(res.error);
      return;
    }
    navigateExternal(res.auth_url);
  };

  const handleRemovePhone = async (id: string) => {
    setContactActionError("");
    const res = await apiFetch(`/api/users/me/phones/${id}`, {
      method: "DELETE",
    });
    if (res.ok) {
      setPhones((prev) => prev.filter((p) => p.id !== id));
    } else {
      const data = await res.json().catch(() => ({}));
      setContactActionError(data.error || "Failed to remove phone number.");
    }
  };

  const handleAddPhone = async () => {
    if (!newPhone) return;
    setAddPhoneLoading(true);
    setAddPhoneError("");
    try {
      const res = await apiFetch("/api/users/me/phones", {
        method: "POST",
        body: JSON.stringify({ phone: normalizePhoneForAPI(newPhone) }),
      });
      if (res.ok) {
        const data = await res.json();
        setShowAddPhone(false);
        await fetchContacts(); // Refresh list immediately
        
        // Auto-open modal for the newly added phone
        if (data.phone?.id) {
          setVerifyContact({
            id: data.phone.id,
            value: data.phone.phone || newPhone,
            type: "phones",
            devCode: typeof data.dev_sms_code === "string" ? data.dev_sms_code : undefined,
          });
        }
        setNewPhone("");
      } else {
        const data = await res.json();
        setAddPhoneError(data.error || "Failed to add phone.");
      }
    } catch (err) {
      console.error("Failed to add phone:", err);
      setAddPhoneError("A network error occurred. Please try again.");
    } finally {
      setAddPhoneLoading(false);
    }
  };

  // ── Connected Accounts helpers ──


  // Disconnect is only safe when there is more than one active login method
  // We count verified manual emails and distinct provider identities

  return (
    <Card data-setting-id="personal-info" variant="glass">
      <CardContent className="p-5 space-y-6">
        <div>
          <h2 className="text-base sm:text-lg font-semibold text-white mb-0.5">Login &amp; Security</h2>
          <p className="text-xs sm:text-sm text-zinc-400">Manage your email addresses, phone numbers, and connected accounts.</p>
        </div>

        {contactActionError && (
          <Alert variant="destructive" onDismiss={() => setContactActionError("")}>
            {contactActionError}
          </Alert>
        )}

        {/* ── Email Addresses ── */}
        <div data-setting-id="emails" className="space-y-3">
          <div className="border-b border-white/[0.08] pb-2">
            <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-300">
              Email Addresses
            </h3>
            <p className="text-xs text-zinc-500 mt-0.5">
              Your primary email is your core sign-in address. Secondary emails are for additional notifications and cannot be used to log in to this account.
            </p>
          </div>

          {contactsLoading ? (
            <div className="space-y-2">
              <Skeleton className="h-12" />
              <Skeleton className="h-12" />
            </div>
          ) : (
            <div className="flex flex-col gap-2">
              {emails.map((emailItem) => {
                const sessionEmail = session?.user?.session_email;
                const isAuthIdentity =
                  session?.user?.auth_method !== "phone" &&
                  Boolean(sessionEmail) &&
                  emailItem.email.toLowerCase() === sessionEmail!.toLowerCase();
                const canRemove = !emailItem.is_primary && emails.length > 1;
                const canSetPrimary = !emailItem.is_primary && emailItem.is_verified;

                // Build a human-readable reason why Remove is disabled
                const removeDisabledReason = emailItem.is_primary
                  ? "This is your primary email. Edit it directly or set another verified email as primary before removing this one."
                  : emails.length <= 1
                  ? "You must have at least one email on your account."
                  : undefined;

                return (
                  <ListCard key={emailItem.id} layout="stacked">
                    <div className="flex flex-col sm:flex-row sm:items-center justify-between w-full gap-3">
                      {/* Left: address + badges */}
                      <div className="flex flex-wrap items-center gap-2 flex-1">
                        {editingEmailId === emailItem.id ? (
                          <div className="flex items-center gap-2 w-full max-w-sm">
                            <Input
                              inputSize="sm"
                              variant="glass"
                              value={editEmailValue}
                              onChange={(e) => setEditEmailValue(e.target.value)}
                              autoFocus
                              onKeyDown={(e) => { if (e.key === 'Enter') handleSaveEmailEdit(emailItem.id); else if (e.key === 'Escape') setEditingEmailId(null); }}
                            />
                            <Button size="xs" onClick={() => handleSaveEmailEdit(emailItem.id)}>Save</Button>
                            <Button variant="ghost" size="xs" onClick={() => setEditingEmailId(null)}>Cancel</Button>
                          </div>
                        ) : (
                          <span className="text-sm text-zinc-100 font-medium">{emailItem.email}</span>
                        )}
                        {emailItem.is_primary && <Badge size="sm">Primary</Badge>}
                        {isAuthIdentity && (
                          <CustomTooltip content="You are currently signed in with this email.">
                            <span>
                              <Badge variant="warning" size="sm" className="cursor-help">Current Session</Badge>
                            </span>
                          </CustomTooltip>
                        )}
                        {!emailItem.is_verified && <Badge variant="warning" size="sm">Unverified</Badge>}
                      </div>

                      {/* Right: actions */}
                      <div className="flex items-center gap-1.5 shrink-0">
                        {!emailItem.is_primary && (
                          <Button
                            variant="outline"
                            size="xs"
                            onClick={() => canSetPrimary && handleSetPrimaryEmail(emailItem.id)}
                            disabled={!canSetPrimary}
                          >
                            Set primary
                          </Button>
                        )}
                        
                        {!emailItem.is_verified && (
                          <Button
                            variant="warning"
                            size="xs"
                            onClick={() => {
                              void apiFetch(`/api/users/me/emails/${encodeURIComponent(emailItem.id)}/resend`, {
                                method: "POST",
                              });
                              setVerifyContact({ id: emailItem.id, value: emailItem.email, type: "emails" });
                            }}
                          >
                            Verify
                          </Button>
                        )}

                        {editingEmailId !== emailItem.id && (
                          <Button
                            variant="ghost"
                            size="xs"
                            onClick={() => { setEditingEmailId(emailItem.id); setEditEmailValue(emailItem.email); }}
                          >
                            Edit
                          </Button>
                        )}

                        {!canRemove && removeDisabledReason ? (
                          <CustomTooltip content={removeDisabledReason} align="right">
                            <span>
                              <Button
                                variant="ghost"
                                size="xs"
                                disabled
                              >
                                Remove
                              </Button>
                            </span>
                          </CustomTooltip>
                        ) : (
                          <Button
                            variant="ghost-danger"
                            size="xs"
                            onClick={() => handleRemoveEmail(emailItem.id)}
                          >
                            Remove
                          </Button>
                        )}
                      </div>
                    </div>

                  </ListCard>
                );
              })}
            </div>
          )}

          {/* Add Email inline form */}
          {showAddEmail ? (
            <div className="border border-white/[0.08] rounded-lg p-3.5 space-y-3 bg-white/[0.025]">
              <FormField
                label="New Email Address"
                type="email"
                value={newEmail}
                onChange={(e) => setNewEmail(e.target.value)}
                error={newEmail && !isValidEmail(newEmail) ? "Please enter a valid email address." : undefined}
              />
              {addEmailError && <Alert variant="destructive">{addEmailError}</Alert>}
              <div className="flex gap-2">
                <Button
                  size="sm"
                  loading={addEmailLoading}
                  onClick={handleAddEmail}
                  disabled={addEmailLoading || !newEmail || !isValidEmail(newEmail)}
                >
                  {addEmailLoading ? "Sending..." : "Send verification"}
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => { setShowAddEmail(false); setNewEmail(""); }}
                >
                  Cancel
                </Button>
              </div>
            </div>
          ) : (
            emails.length >= 2 ? (
              <p className="text-xs text-zinc-500 italic">Maximum of 2 emails allowed per account.</p>
            ) : (
              <Button
                variant="outline"
                size="sm"
                onClick={() => setShowAddEmail(true)}
              >
                + Add email
              </Button>
            )
          )}
        </div>

        {/* ── Phone Numbers ── */}
        <div data-setting-id="phones" className="space-y-3">
          <div className="border-b border-white/[0.08] pb-2">
            <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-300">
              Phone Numbers
            </h3>
            <p className="text-xs text-zinc-500 mt-0.5">
              Your primary phone is kept on file for account security. Secondary phone numbers receive notifications only and cannot be used to sign in.
            </p>
          </div>

          {contactsLoading ? (
            <div className="space-y-2">
              <Skeleton className="h-12" />
              <Skeleton className="h-12" />
            </div>
          ) : (
            <div className="flex flex-col gap-2">
              {phones.map((phoneItem) => {
                const sessionPhone = session?.user?.session_phone;
                const isAuthIdentity =
                  session?.user?.auth_method === "phone" &&
                  Boolean(sessionPhone) &&
                  phoneItem.phone === sessionPhone;
                const canRemove = !phoneItem.is_primary && phones.length > 1 && !isAuthIdentity;
                const canSetPrimary = !phoneItem.is_primary;

                const removeDisabledReason = phoneItem.is_primary
                  ? "This is your primary phone. Edit it directly or set another phone as primary before removing this one."
                  : isAuthIdentity
                  ? "This phone number is being used in your current session."
                  : phones.length <= 1
                  ? "You must have at least one phone number on your account."
                  : undefined;

                return (
                  <ListCard key={phoneItem.id} layout="stacked">
                    <div className="flex flex-col sm:flex-row sm:items-center justify-between w-full gap-3">
                      {/* Left: number + badges */}
                      <div className="flex flex-wrap items-center gap-2 flex-1">
                        {editingPhoneId === phoneItem.id ? (
                          <div className="flex items-center gap-2 w-full max-w-sm">
                            <Input
                              inputSize="sm"
                              variant="glass"
                              value={editPhoneValue}
                              onChange={(e) => setEditPhoneValue(formatPhone(e.target.value))}
                              prefixText="+1"
                              autoFocus
                              onKeyDown={(e) => { if (e.key === 'Enter') handleSavePhoneEdit(phoneItem.id); else if (e.key === 'Escape') setEditingPhoneId(null); }}
                            />
                            <Button size="xs" onClick={() => handleSavePhoneEdit(phoneItem.id)}>Save</Button>
                            <Button variant="ghost" size="xs" onClick={() => setEditingPhoneId(null)}>Cancel</Button>
                          </div>
                        ) : (
                          <span className="text-sm text-zinc-100 font-medium tabular-nums">{formatPhone(phoneItem.phone)}</span>
                        )}
                        {phoneItem.is_primary && <Badge size="sm">Primary</Badge>}
                        {isAuthIdentity && (
                          <CustomTooltip content="You are currently signed in with this phone number.">
                            <span>
                              <Badge variant="warning" size="sm" className="cursor-help">Current Session</Badge>
                            </span>
                          </CustomTooltip>
                        )}
                        {!phoneItem.is_verified && <Badge variant="warning" size="sm">Unverified</Badge>}
                      </div>

                      {/* Right: actions */}
                      <div className="flex items-center gap-1.5 shrink-0">
                        {!phoneItem.is_primary && (
                          <Button
                            variant="outline"
                            size="xs"
                            onClick={() => canSetPrimary && handleSetPrimaryPhone(phoneItem.id)}
                            disabled={!canSetPrimary}
                          >
                            Set primary
                          </Button>
                        )}
                        
                        {!phoneItem.is_verified && (
                          <Button
                            variant="warning"
                            size="xs"
                            onClick={async () => {
                              const res = await apiFetch(`/api/users/me/phones/${encodeURIComponent(phoneItem.id)}/resend`, {
                                method: "POST",
                              });
                              const data = await res.json().catch(() => ({}));
                              setVerifyContact({
                                id: phoneItem.id,
                                value: phoneItem.phone,
                                type: "phones",
                                devCode: typeof data.dev_sms_code === "string" ? data.dev_sms_code : undefined,
                              });
                            }}
                          >
                            Verify
                          </Button>
                        )}

                        {editingPhoneId !== phoneItem.id && (
                          <Button
                            variant="ghost"
                            size="xs"
                            onClick={() => { setEditingPhoneId(phoneItem.id); setEditPhoneValue(formatPhone(phoneItem.phone)); }}
                          >
                            Edit
                          </Button>
                        )}

                        {!canRemove && removeDisabledReason ? (
                          <CustomTooltip content={removeDisabledReason} align="right">
                            <span>
                              <Button
                                variant="ghost"
                                size="xs"
                                disabled
                              >
                                Remove
                              </Button>
                            </span>
                          </CustomTooltip>
                        ) : (
                          <Button
                            variant="ghost-danger"
                            size="xs"
                            onClick={() => handleRemovePhone(phoneItem.id)}
                          >
                            Remove
                          </Button>
                        )}
                      </div>
                    </div>
                  </ListCard>
                );
              })}
            </div>
          )}

          {/* Add Phone inline form */}
          {showAddPhone ? (
            <div className="border border-white/[0.08] rounded-lg p-3.5 space-y-3 bg-white/[0.025]">
              <FormField
                label="New Phone Number"
                type="tel"
                prefixText="+1"
                value={newPhone}
                onChange={(e) => setNewPhone(formatPhone(e.target.value))}
                error={newPhone && !isValidPhone(newPhone) ? "Please enter a valid 10-digit phone number." : undefined}
              />
              {addPhoneError && <Alert variant="destructive">{addPhoneError}</Alert>}
              <div className="flex gap-2">
                <Button
                  size="sm"
                  loading={addPhoneLoading}
                  onClick={handleAddPhone}
                  disabled={addPhoneLoading || !newPhone || !isValidPhone(newPhone)}
                >
                  {addPhoneLoading ? "Sending..." : "Send verification"}
                </Button>
                <Button
                  variant="ghost"
                  size="sm"
                  onClick={() => { setShowAddPhone(false); setNewPhone(""); }}
                >
                  Cancel
                </Button>
              </div>
            </div>
          ) : (
            phones.length >= 2 ? (
              <p className="text-xs text-zinc-500 italic">Maximum of 2 phone numbers allowed per account.</p>
            ) : (
              <Button
                variant="outline"
                size="sm"
                onClick={() => setShowAddPhone(true)}
              >
                + Add phone
              </Button>
            )
          )}
        </div>

        {/* ── Linked Accounts ── */}
        <div data-setting-id="connections" className="space-y-3">
          <div className="border-b border-white/[0.08] pb-2">
            <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-300">Linked Accounts</h3>
            <p className="text-xs text-zinc-500 leading-relaxed max-w-2xl mt-0.5">
              Connect any number of social and email providers for quick sign-in and future sharing integrations. Your primary email and phone keep your account accessible, so linked providers can always be disconnected.
              <strong className="text-zinc-300 block mt-1 font-medium">
                Note: Each external account can only be linked to one Limitless Hoops account at a time. When connecting an account that has an email or phone you haven&apos;t saved yet, we will ask if you want to add it as a secondary contact.
              </strong>
            </p>
          </div>

          <div className="flex flex-col gap-2">
            {PROVIDER_LIST.map(({ id: provider, label: defaultLabel }) => {
              const info = providerCatalog.find((p) => p.id === provider);
              const providerName = info?.label ?? defaultLabel;
              const isConfigured = info?.enabled ?? false;
              const providerConns = connections.filter((c) => c.provider === provider);
              const hasPrimaryEmail = emails.some((e) => e.is_primary);
              const hasVerifiedPrimaryPhone = phones.some((p) => p.is_primary && p.is_verified);
              const activeLoginConns = connections.filter((c) => c.status === "active" && c.can_login).length;

              if (providerConns.length === 0) {
                return (
                  <ListCard key={provider}>
                    <div className="flex items-center gap-3">
                      <ProviderIconBadge provider={provider} />
                      <div>
                        <p className="text-sm font-semibold text-zinc-100">{providerName}</p>
                        <p className="text-xs text-zinc-500">
                          {isConfigured ? "Not connected" : "Not configured on server"}
                        </p>
                      </div>
                    </div>
                    <Button
                      variant="outline"
                      size="sm"
                      loading={connectingProvider === provider}
                      disabled={!isConfigured || connectingProvider === provider}
                      onClick={() => handleConnectProvider(provider, ["sign_in"])}
                    >
                      {connectingProvider === provider
                        ? "Redirecting..."
                        : isConfigured
                        ? "Connect"
                        : "Unavailable"}
                    </Button>
                  </ListCard>
                );
              }

              return providerConns.map((conn) => {
                const label = conn.display_name || (conn.username ? `@${conn.username}` : conn.email) || providerName;
                const detail = [
                  conn.display_name || (conn.username ? `@${conn.username}` : ""),
                  conn.email,
                ]
                  .filter(Boolean)
                  .join(" • ");
                const disconnectDisabled = !hasPrimaryEmail && !(phoneLoginEnabled && hasVerifiedPrimaryPhone) && activeLoginConns <= 1;
                const unsavedEmail =
                  conn.email && !emails.some((e) => e.email.toLowerCase() === conn.email!.toLowerCase())
                    ? conn.email
                    : undefined;
                const unsavedPhone =
                  conn.phone && !phones.some((p) => p.phone === conn.phone)
                    ? conn.phone
                    : undefined;

                return (
                  <ListCard key={conn.id} className="gap-3">
                    <div className="flex items-center gap-3">
                      <ProviderIconBadge provider={provider} />
                      <div>
                        <p className="text-sm font-semibold text-zinc-100">{providerName}</p>
                        <div className="flex flex-col mt-1 gap-1">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <Badge variant={conn.status === "active" ? "success" : "warning"} size="xs" dot className="w-fit">
                              {conn.status === "active" ? "Connected" : "Needs re-auth"}
                            </Badge>
                            {conn.capabilities.map((cap) => (
                              <Badge key={cap} size="xs" variant="secondary">
                                {CAPABILITY_LABELS[cap] ?? cap}
                              </Badge>
                            ))}
                          </div>
                          {detail && <p className="text-[11px] text-zinc-400">{detail}</p>}
                        </div>
                      </div>
                    </div>

                    <div className="flex flex-wrap items-center gap-2 sm:ml-auto">
                      {(unsavedEmail || unsavedPhone) && (
                        <Button
                          variant="outline"
                          size="xs"
                          onClick={() =>
                            setPendingLinkResult({
                              connection: conn,
                              suggested_email: unsavedEmail,
                              suggested_email_verified: conn.email_verified,
                              suggested_phone: unsavedPhone,
                            })
                          }
                        >
                          Add secondary contact
                        </Button>
                      )}
                      {isConfigured && conn.status !== "active" && (
                        <Button
                          variant="outline"
                          size="xs"
                          disabled={connectingProvider === provider}
                          onClick={() => handleConnectProvider(provider, ["sign_in"])}
                        >
                          Reconnect
                        </Button>
                      )}
                      {disconnectDisabled ? (
                        <CustomTooltip
                          content="Add a primary email address before disconnecting your only active login method."
                          align="right"
                        >
                          <span>
                            <Button
                              variant="outline"
                              size="xs"
                              disabled
                            >
                              Disconnect
                            </Button>
                          </span>
                        </CustomTooltip>
                      ) : (
                        <Button
                          variant="outline"
                          size="xs"
                          onClick={() => {
                            setDisconnectTarget({ id: conn.id, provider, label });
                            setIsDisconnectOpen(true);
                          }}
                          className="hover:border-red-500/40 hover:bg-red-500/10 hover:text-red-400"
                        >
                          Disconnect
                        </Button>
                      )}
                    </div>
                  </ListCard>
                );
              });
            })}
          </div>
        </div>

        {/* ── Emergency Recovery Codes ── */}
        <div data-setting-id="recovery-codes" className="space-y-3">
          <div className="border-b border-white/[0.08] pb-2 flex flex-wrap items-center justify-between gap-2">
            <div>
              <h3 className="text-xs font-semibold uppercase tracking-wider text-zinc-300">
                Emergency Recovery Codes
              </h3>
              <p className="text-xs text-zinc-500 mt-0.5">
                Single-use backup codes that restore account access if you lose all emails, phones, and linked social logins.
              </p>
            </div>
            {recoveryStatus && (
              <Badge
                variant={recoveryStatus.remaining_count > 0 ? "success" : "warning"}
                size="xs"
              >
                {recoveryStatus.remaining_count > 0
                  ? `${recoveryStatus.remaining_count} of ${recoveryStatus.total_count} unused`
                  : "Not set up"}
              </Badge>
            )}
          </div>

          <ListCard>
            <div className="min-w-0">
              <p className="text-sm font-medium text-zinc-100">
                {recoveryStatus && recoveryStatus.total_count > 0
                  ? `${recoveryStatus.remaining_count} unused emergency codes remaining`
                  : "No recovery codes generated yet"}
              </p>
              <p className="text-xs text-zinc-400 mt-0.5">
                {recoveryStatus?.generated_at
                  ? `Last generated ${new Date(recoveryStatus.generated_at).toLocaleDateString()}. Regenerating replaces all older codes.`
                  : "Recommended: Generate 8 printable codes and store them in a password manager or safe place."}
              </p>
            </div>
            <Button
              size="xs"
              variant={recoveryStatus && recoveryStatus.total_count > 0 ? "outline" : "primary"}
              loading={regenLoading}
              disabled={regenLoading}
              onClick={async () => {
                setContactActionError("");
                setRegenLoading(true);
                const res = await regenerateRecoveryCodes();
                setRegenLoading(false);
                if (!res.ok) {
                  setContactActionError(res.error);
                  return;
                }
                setGeneratedCodes(res.codes);
                setRecoveryStatus({
                  remaining_count: res.remaining_count,
                  total_count: res.total_count,
                  generated_at: res.generated_at,
                });
                void refreshNotifications();
              }}
            >
              {recoveryStatus && recoveryStatus.total_count > 0 ? "Regenerate codes" : "Generate codes"}
            </Button>
          </ListCard>
        </div>
      </CardContent>

      <RecoveryCodesModal
        isOpen={Boolean(generatedCodes)}
        codes={generatedCodes || []}
        onClose={() => setGeneratedCodes(null)}
      />

      <DisconnectSocialModal
        isOpen={isDisconnectOpen}
        onClose={() => setIsDisconnectOpen(false)}
        connectionId={disconnectTarget?.id}
        provider={disconnectTarget?.provider || ""}
        accountLabel={disconnectTarget?.label}
        onSuccess={() => {
          fetchContacts();
          loadSession();
          void refreshNotifications();
        }}
      />
      <SecondaryContactModal
        isOpen={Boolean(pendingLinkResult)}
        linkResult={pendingLinkResult}
        existingEmails={emails}
        existingPhones={phones}
        onClose={() => setPendingLinkResult(null)}
        onSuccess={() => {
          fetchContacts();
          loadSession();
          void refreshNotifications();
        }}
      />
      {verifyContact && (
        <VerifyContactModal
          isOpen={true}
          onClose={() => setVerifyContact(null)}
          contactId={verifyContact.id}
          contactValue={verifyContact.value}
          contactType={verifyContact.type}
          helperText={verifyContact.helperText}
          devCode={verifyContact.devCode}
          onSuccess={() => {
            fetchContacts();
            loadSession();
            void refreshNotifications();
          }}
        />
      )}
    </Card>
  );
}

// ─── NotificationsTab ─────────────────────────────────────────────────────────

type NotificationCategoryDef = {
  key: NotificationPreference["category"];
  label: string;
  comingSoon?: boolean;
};

const NOTIFICATION_CATEGORIES: NotificationCategoryDef[] = [
  { key: "billing", label: "Billing" },
  { key: "events", label: "Events", comingSoon: true },
  { key: "announcements", label: "Announcements", comingSoon: true },
  { key: "security", label: "Security" },
];

const CONTACT_NOTIFICATION_CATEGORIES = NOTIFICATION_CATEGORIES.filter(
  (cat) => cat.key !== "security",
);

const MAX_HOUSEHOLD_CONTACTS = 10;

const EVENT_CATEGORY_META: Record<
  NotificationEventRecord["category"],
  { label: string; badgeVariant: "warning" | "info" | "secondary" }
> = {
  security: { label: "Security", badgeVariant: "warning" },
  billing: { label: "Billing", badgeVariant: "info" },
  account: { label: "Account", badgeVariant: "secondary" },
};

function NotificationsTab() {
  const { session } = useAuth();

  const [preferences, setPreferences] = useState<NotificationPreference[]>([]);
  const [notifLoading, setNotifLoading] = useState(false);
  const [prefError, setPrefError] = useState("");

  const renderCategoryHeader = (cat: NotificationCategoryDef) => (
    <th key={cat.key} className="text-center text-xs text-zinc-400 font-medium pb-2.5 px-2">
      <div className="inline-flex flex-col items-center gap-1">
        <span>{cat.label}</span>
        {cat.comingSoon && (
          <Badge variant="secondary" size="xs" className="text-[10px] font-normal">
            Coming soon
          </Badge>
        )}
      </div>
    </th>
  );

  useEffect(() => {
    const fetchData = async () => {
      if (!session?.access_token) return;
      setNotifLoading(true);
      try {
        const prefRes = await apiFetch("/api/users/me/notifications");
        if (prefRes.ok) setPreferences(await prefRes.json());
      } catch (err) {
        console.error("Failed to fetch notification preferences:", err);
      } finally {
        setNotifLoading(false);
      }
    };
    fetchData();
  }, [session?.access_token]);

  const handleToggle = async (pref: NotificationPreference) => {
    // Security notifications on the primary contact cannot be disabled
    if (pref.category === "security" && pref.is_primary) return;

    const newEnabled = !pref.enabled;
    setPrefError("");
    // Optimistic update
    setPreferences((prev) =>
      prev.map((p) => (p.id === pref.id ? { ...p, enabled: newEnabled } : p))
    );

    try {
      const res = await apiFetch(`/api/users/me/notifications/${pref.id}`, {
        method: "PUT",
        body: JSON.stringify({ enabled: newEnabled }),
      });
      if (!res.ok) {
        const data = await res.json().catch(() => ({}));
        throw new Error(data.error || "Failed to update preference");
      }
    } catch (err) {
      setPrefError(err instanceof Error ? err.message : "Failed to update preference");
      // Revert on error
      setPreferences((prev) =>
        prev.map((p) => (p.id === pref.id ? { ...p, enabled: pref.enabled } : p))
      );
    }
  };

  const ownerPrefs = useMemo(
    () => preferences.filter((p) => p.target_type === "email" || p.target_type === "phone"),
    [preferences],
  );
  const contactPrefs = useMemo(
    () => preferences.filter((p) => p.target_type === "contact_email" || p.target_type === "contact_phone"),
    [preferences],
  );

  const ownerTargetKeys = Array.from(
    new Set(ownerPrefs.map((p) => `${p.target_type}:${p.target_id}`)),
  );
  const contactTargetKeys = Array.from(
    new Set(contactPrefs.map((p) => `${p.target_type}:${p.target_id}`)),
  );

  const countEnabled = (category: NotificationPreference["category"], channel: "email" | "phone") =>
    preferences.filter(
      (p) =>
        p.category === category &&
        p.enabled &&
        (channel === "email"
          ? p.target_type === "email" || p.target_type === "contact_email"
          : p.target_type === "phone" || p.target_type === "contact_phone"),
    ).length;

  return (
    <div className="space-y-5">
      {/* Section 1 — My Notification Preferences */}
      <Card data-setting-id="notifications-owner" variant="glass">
        <CardContent className="p-5 space-y-4">
          <div>
            <h2 className="text-base sm:text-lg font-semibold text-white mb-0.5">My Notification Preferences</h2>
            <p className="text-xs sm:text-sm text-zinc-400">
              Choose which notifications each of your verified emails and phone numbers receives.
            </p>
            {!notifLoading && preferences.length > 0 && (
              <div className="flex flex-wrap gap-2 mt-2">
                <Badge variant="outline" size="xs">
                  Billing: {countEnabled("billing", "email")}/2 emails, {countEnabled("billing", "phone")}/2 phones
                </Badge>
                <Badge variant="outline" size="xs">
                  Events: {countEnabled("events", "email")}/5 emails, {countEnabled("events", "phone")}/5 phones
                </Badge>
                <Badge variant="outline" size="xs">
                  Announcements: {countEnabled("announcements", "email")}/5 emails, {countEnabled("announcements", "phone")}/5 phones
                </Badge>
              </div>
            )}
          </div>

          {prefError && (
            <Alert variant="destructive" onDismiss={() => setPrefError("")}>
              {prefError}
            </Alert>
          )}

          {notifLoading ? (
            <div className="space-y-2">
              <Skeleton className="h-10" />
              <Skeleton className="h-10" />
            </div>
          ) : ownerTargetKeys.length === 0 ? (
            <EmptyState
              compact
              description="No notification preferences found. Add and verify emails or phone numbers in Login & Security."
            />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead>
                  <tr className="border-b border-white/[0.08]">
                    <th className="text-left text-xs text-zinc-400 font-medium pb-2.5 pr-4 w-1/3">Contact</th>
                    {NOTIFICATION_CATEGORIES.map(renderCategoryHeader)}
                  </tr>
                </thead>
                <tbody>
                  {ownerTargetKeys.map((targetKey) => {
                    const rowPrefs = ownerPrefs.filter((p) => `${p.target_type}:${p.target_id}` === targetKey);
                    const sample = rowPrefs[0];
                    const rawVal = sample?.contact_value ?? targetKey;
                    const contactLabel = sample?.target_type === "phone" ? formatPhone(rawVal) : rawVal;
                    const isPrimary = sample?.is_primary ?? false;

                    return (
                      <tr key={targetKey} className="border-b border-white/[0.05] last:border-0">
                        <td className="py-3 pr-4">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="text-sm text-zinc-100 font-medium">{contactLabel}</span>
                            {isPrimary && <Badge size="xs">Primary</Badge>}
                          </div>
                        </td>
                        {NOTIFICATION_CATEGORIES.map((cat) => {
                          const pref = rowPrefs.find((p) => p.category === cat.key);
                          const isSecurityPrimary = cat.key === "security" && isPrimary;

                          return (
                            <td key={cat.key} className="py-3 px-2 text-center">
                              {isSecurityPrimary ? (
                                <CustomTooltip content="Cannot disable security notifications on your primary contact." align="right">
                                  <span
                                    tabIndex={0}
                                    aria-label="Security notifications locked on primary contact"
                                    className="inline-flex items-center justify-center rounded p-1 text-zinc-400 cursor-help"
                                  >
                                    <svg className="h-3.5 w-3.5" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="2" aria-hidden="true">
                                      <rect width="18" height="11" x="3" y="11" rx="2" ry="2" />
                                      <path d="M7 11V7a5 5 0 0 1 10 0v4" />
                                    </svg>
                                  </span>
                                </CustomTooltip>
                              ) : pref ? (
                                <div className="inline-flex items-center justify-center">
                                  <Switch
                                    size="sm"
                                    checked={pref.enabled}
                                    onChange={() => handleToggle(pref)}
                                    aria-label={`${cat.label} notifications for ${contactLabel}`}
                                  />
                                </div>
                              ) : (
                                <span className="text-zinc-600">—</span>
                              )}
                            </td>
                          );
                        })}
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </CardContent>
      </Card>

      {/* Section 2 — Household Contacts */}
      <Card data-setting-id="notifications-contacts" variant="glass">
        <CardContent className="p-5 space-y-4">
          <div>
            <h2 className="text-base sm:text-lg font-semibold text-white mb-0.5">Household Contacts</h2>
            <p className="text-xs sm:text-sm text-zinc-400">
              Choose which billing, events, and announcement notifications each household contact&apos;s email and phone receive.
            </p>
          </div>

          {notifLoading ? (
            <div className="space-y-2">
              <Skeleton className="h-10" />
            </div>
          ) : contactTargetKeys.length === 0 ? (
            <EmptyState compact description="No household contact emails or phone numbers added yet. Add contacts in Household & Contacts." />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead>
                  <tr className="border-b border-white/[0.08]">
                    <th className="text-left text-xs text-zinc-400 font-medium pb-2.5 pr-4 w-2/5">Household Contact</th>
                    {CONTACT_NOTIFICATION_CATEGORIES.map(renderCategoryHeader)}
                  </tr>
                </thead>
                <tbody>
                  {contactTargetKeys.map((targetKey) => {
                    const rowPrefs = contactPrefs.filter((p) => `${p.target_type}:${p.target_id}` === targetKey);
                    const sample = rowPrefs[0];
                    const isPhone = sample?.target_type === "contact_phone";
                    const formattedValue = sample?.contact_value
                      ? isPhone
                        ? formatPhone(sample.contact_value)
                        : sample.contact_value
                      : targetKey;

                    return (
                      <tr key={targetKey} className="border-b border-white/[0.05] last:border-0">
                        <td className="py-3 pr-4">
                          <div className="flex flex-col">
                            <span className="text-sm text-zinc-100 font-medium">
                              {sample?.contact_name || "Household Contact"}
                            </span>
                            <span className="text-xs text-zinc-400">
                              {formattedValue}
                            </span>
                          </div>
                        </td>
                        {CONTACT_NOTIFICATION_CATEGORIES.map((cat) => {
                          const pref = rowPrefs.find((p) => p.category === cat.key);
                          return (
                            <td key={cat.key} className="py-3 px-2 text-center">
                              {pref ? (
                                <div className="inline-flex items-center justify-center">
                                  <Switch
                                    size="sm"
                                    checked={pref.enabled}
                                    onChange={() => handleToggle(pref)}
                                    aria-label={`${cat.label} notifications for ${sample?.contact_name || formattedValue}`}
                                  />
                                </div>
                              ) : (
                                <span className="text-zinc-600">—</span>
                              )}
                            </td>
                          );
                        })}
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

// ─── ActivityTab ──────────────────────────────────────────────────────────────

function ActivityTab() {
  const { session } = useAuth();
  const navigate = useNavigate();
  const { items: centerItems, unreadCount } = useNotificationCenter();

  const SESSIONS_PAGE_SIZE = 5;
  const EVENTS_PAGE_SIZE = 8;

  const [sessions, setSessions] = useState<SessionActivityItem[]>([]);
  const [sessionsPage, setSessionsPage] = useState(1);
  const [sessionsTotal, setSessionsTotal] = useState(0);
  const [sessionsTotalPages, setSessionsTotalPages] = useState(1);
  const [otherActiveCount, setOtherActiveCount] = useState(0);
  const [sessionsLoading, setSessionsLoading] = useState(false);
  const [revokingSessionId, setRevokingSessionId] = useState<string | null>(null);

  const [events, setEvents] = useState<NotificationEventRecord[]>([]);
  const [eventsPage, setEventsPage] = useState(1);
  const [eventsTotal, setEventsTotal] = useState(0);
  const [eventsTotalPages, setEventsTotalPages] = useState(1);
  const [eventsLoading, setEventsLoading] = useState(false);
  const [categoryFilter, setCategoryFilter] = useState<"all" | NotificationEventRecord["category"]>("all");
  const [exportingPDF, setExportingPDF] = useState(false);
  const [exportError, setExportError] = useState("");
  const [exportBlobURL, setExportBlobURL] = useState<string | null>(null);

  const reloadSessions = useCallback(async (page = sessionsPage) => {
    if (!session?.access_token) return;
    setSessionsLoading(true);
    try {
      const sessRes = await fetchMySessions(page, SESSIONS_PAGE_SIZE);
      setSessions(sessRes.sessions);
      setSessionsTotal(sessRes.total);
      setSessionsTotalPages(sessRes.total_pages);
      setOtherActiveCount(sessRes.other_active_count);
    } finally {
      setSessionsLoading(false);
    }
  }, [session?.access_token, sessionsPage]);

  const reloadEvents = useCallback(async (page = eventsPage, category = categoryFilter) => {
    if (!session?.access_token) return;
    setEventsLoading(true);
    try {
      const evRes = await fetchNotificationEventsPage({
        page,
        pageSize: EVENTS_PAGE_SIZE,
        category,
      });
      setEvents(evRes.items);
      setEventsTotal(evRes.total);
      setEventsTotalPages(evRes.total_pages);
    } finally {
      setEventsLoading(false);
    }
  }, [categoryFilter, eventsPage, session?.access_token]);

  useEffect(() => {
    if (!session?.access_token) return;
    let active = true;
    const run = async () => {
      const sessRes = await fetchMySessions(sessionsPage, SESSIONS_PAGE_SIZE);
      if (!active) return;
      setSessions(sessRes.sessions);
      setSessionsTotal(sessRes.total);
      setSessionsTotalPages(sessRes.total_pages);
      setOtherActiveCount(sessRes.other_active_count);
      setSessionsLoading(false);
    };
    void run();
    return () => {
      active = false;
    };
  }, [session?.access_token, sessionsPage, centerItems.length, unreadCount]);

  useEffect(() => {
    if (!session?.access_token) return;
    let active = true;
    const run = async () => {
      const evRes = await fetchNotificationEventsPage({
        page: eventsPage,
        pageSize: EVENTS_PAGE_SIZE,
        category: categoryFilter,
      });
      if (!active) return;
      setEvents(evRes.items);
      setEventsTotal(evRes.total);
      setEventsTotalPages(evRes.total_pages);
      setEventsLoading(false);
    };
    void run();
    return () => {
      active = false;
    };
  }, [session?.access_token, eventsPage, categoryFilter, centerItems.length, unreadCount]);

  return (
    <div className="space-y-5">
      {/* Section 1 — Active Sessions & Devices */}
      <Card data-setting-id="sessions" variant="glass">
        <CardContent className="p-5 space-y-4">
          <div className="flex flex-wrap items-start justify-between gap-3">
            <div>
              <h2 className="text-base sm:text-lg font-semibold text-white mb-0.5">
                Active Sessions &amp; Devices
              </h2>
              <p className="text-xs sm:text-sm text-zinc-400">
                Inspect signed-in devices, IP addresses, and locations. Signing out a session revokes access immediately.
              </p>
            </div>
            {otherActiveCount > 0 && (
              <Button
                size="xs"
                variant="outline"
                loading={revokingSessionId === "others"}
                onClick={async () => {
                  setRevokingSessionId("others");
                  const ok = await revokeOtherSessions();
                  setRevokingSessionId(null);
                  if (ok) {
                    await Promise.all([reloadSessions(sessionsPage), reloadEvents(1, categoryFilter)]);
                    setEventsPage(1);
                  }
                }}
              >
                Sign out other sessions ({otherActiveCount})
              </Button>
            )}
          </div>

          {sessionsLoading ? (
            <div className="space-y-2">
              <Skeleton className="h-14" />
              <Skeleton className="h-14" />
            </div>
          ) : sessions.length === 0 ? (
            <EmptyState compact description="No sign-in sessions recorded yet." />
          ) : (
            <div className="space-y-2.5">
              {sessions.map((sess) => {
                const methodLabel =
                  sess.provider && sess.provider !== "manual"
                    ? sess.provider.charAt(0).toUpperCase() + sess.provider.slice(1)
                    : sess.auth_method === "phone"
                    ? "Phone"
                    : sess.auth_method === "recovery"
                    ? "Recovery"
                    : "Email";
                const identityLabel =
                  sess.session_email || (sess.session_phone ? formatPhone(sess.session_phone) : "");

                return (
                  <ListCard key={sess.id} layout="stacked">
                    <div className="flex flex-col sm:flex-row sm:items-center justify-between w-full gap-3">
                      <div className="space-y-1 min-w-0">
                        <div className="flex flex-wrap items-center gap-2">
                          <span className="text-sm font-medium text-white">
                            {sess.device_label || "Web Browser"}
                          </span>
                          <Badge variant="secondary" size="xs">
                            {methodLabel}
                          </Badge>
                          {sess.is_current ? (
                            <Badge variant="success" size="xs">Current Session</Badge>
                          ) : sess.status === "active" ? (
                            <Badge variant="outline" size="xs">Active</Badge>
                          ) : sess.status === "revoked" ? (
                            <Badge variant="secondary" size="xs">Signed out</Badge>
                          ) : (
                            <Badge variant="secondary" size="xs">Expired</Badge>
                          )}
                        </div>
                        <p className="text-xs text-zinc-400">
                          {[
                            identityLabel,
                            sess.location,
                            sess.ip_address ? `IP ${sess.ip_address}` : "",
                          ]
                            .filter(Boolean)
                            .join(" • ")}
                        </p>
                        <p className="text-[11px] text-zinc-500">
                          Signed in {new Date(sess.created_at).toLocaleString()}
                          {sess.last_used_at
                            ? ` • Last active ${new Date(sess.last_used_at).toLocaleString()}`
                            : ""}
                        </p>
                      </div>
                      {sess.status === "active" && !sess.is_current && (
                        <Button
                          size="xs"
                          variant="ghost-danger"
                          className="shrink-0"
                          loading={revokingSessionId === sess.id}
                          onClick={async () => {
                            setRevokingSessionId(sess.id);
                            const ok = await revokeSession(sess.id);
                            setRevokingSessionId(null);
                            if (ok) {
                              await Promise.all([reloadSessions(sessionsPage), reloadEvents(1, categoryFilter)]);
                              setEventsPage(1);
                            }
                          }}
                        >
                          Sign out
                        </Button>
                      )}
                    </div>
                  </ListCard>
                );
              })}

              <Pagination
                variant="default"
                size="sm"
                showSummary
                currentPage={sessionsPage}
                totalPages={sessionsTotalPages}
                totalItems={sessionsTotal}
                pageSize={SESSIONS_PAGE_SIZE}
                onPageChange={(p) => setSessionsPage(p)}
                className="pt-2"
              />
            </div>
          )}
        </CardContent>
      </Card>

      {/* Section 2 — Account Activity Log */}
      <Card data-setting-id="account-activity-log" variant="glass">
        <CardContent className="p-5 space-y-4">
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-3">
            <div>
              <h2 className="text-base sm:text-lg font-semibold text-white mb-0.5">Account Activity Log</h2>
              <p className="text-xs sm:text-sm text-zinc-400">
                Chronological history of sign-ins, sign-outs, security changes, household updates, and membership billing events.
              </p>
            </div>
            <div className="flex flex-wrap gap-1.5">
              {(["all", "security", "account", "billing"] as const).map((cat) => (
                <Button
                  key={cat}
                  size="xs"
                  variant={categoryFilter === cat ? "primary" : "outline"}
                  onClick={() => {
                    setCategoryFilter(cat);
                    setEventsPage(1);
                  }}
                >
                  {cat === "all" ? "All" : EVENT_CATEGORY_META[cat].label}
                </Button>
              ))}
            </div>
          </div>

          {eventsLoading ? (
            <div className="space-y-2">
              <Skeleton className="h-14" />
              <Skeleton className="h-14" />
            </div>
          ) : events.length === 0 ? (
            <EmptyState
              compact
              description="No account activity has been recorded for this filter yet."
            />
          ) : (
            <div className="space-y-2.5">
              {events.map((ev) => {
                const meta = EVENT_CATEGORY_META[ev.category] ?? EVENT_CATEGORY_META.account;
                return (
                  <div
                    key={ev.id}
                    className="flex flex-col sm:flex-row sm:items-center justify-between gap-3 rounded-xl border border-white/[0.08] bg-white/[0.02] p-3.5"
                  >
                    <div className="space-y-1 min-w-0">
                      <div className="flex flex-wrap items-center gap-2">
                        <Badge variant={meta.badgeVariant} size="xs">
                          {meta.label}
                        </Badge>
                        {!ev.read_at && (
                          <span className="h-1.5 w-1.5 rounded-full bg-red-500" aria-label="Unread activity" />
                        )}
                        <span className="text-sm font-medium text-white truncate">{ev.title}</span>
                      </div>
                      <p className="text-xs text-zinc-400">{ev.summary}</p>
                      <div className="flex flex-wrap items-center gap-2 text-[11px] text-zinc-500">
                        <span>{new Date(ev.created_at).toLocaleString()}</span>
                        {ev.channels_delivered && (
                          <>
                            <span>•</span>
                            <span>{ev.channels_delivered}</span>
                          </>
                        )}
                      </div>
                    </div>
                    {ev.action_href && ev.action_label && (
                      <Button
                        size="xs"
                        variant="outline"
                        className="shrink-0"
                        onClick={() => navigate(ev.action_href!)}
                      >
                        {ev.action_label}
                      </Button>
                    )}
                  </div>
                );
              })}

              <Pagination
                variant="default"
                size="sm"
                showSummary
                showFirstLast
                currentPage={eventsPage}
                totalPages={eventsTotalPages}
                totalItems={eventsTotal}
                pageSize={EVENTS_PAGE_SIZE}
                onPageChange={(p) => setEventsPage(p)}
                className="pt-2"
              />
            </div>
          )}
        </CardContent>
      </Card>

      {/* Section 3 — Export Your Data */}
      <Card data-setting-id="export-data" variant="glass">
        <CardContent className="p-5 space-y-3">
          <div className="flex flex-col sm:flex-row sm:items-center justify-between gap-4">
            <div>
              <h2 className="text-base sm:text-lg font-semibold text-white mb-0.5">Export Your Data</h2>
              <p className="text-xs sm:text-sm text-zinc-400">
                Generate a PDF copy of your profile, household contacts, dependents, memberships, active sessions, and full activity log. Opens in a new tab ready to view or download.
              </p>
            </div>
            <div className="flex items-center gap-2 shrink-0">
              {exportBlobURL && (
                <a
                  href={exportBlobURL}
                  download="limitless-hoops-account-data.pdf"
                  className="text-xs font-medium text-zinc-300 hover:text-white underline px-2 py-1"
                >
                  Download PDF
                </a>
              )}
              <Button
                variant="outline"
                size="sm"
                loading={exportingPDF}
                disabled={exportingPDF}
                onClick={async () => {
                  setExportError("");
                  // Open tab synchronously on user click so browsers never block the popup.
                  const previewTab = window.open("", "_blank");
                  setExportingPDF(true);
                  const res = await exportMyDataPDF();
                  setExportingPDF(false);
                  if (!res.ok) {
                    previewTab?.close();
                    setExportError(res.error);
                    return;
                  }
                  if (exportBlobURL) {
                    URL.revokeObjectURL(exportBlobURL);
                  }
                  const blobURL = URL.createObjectURL(res.blob);
                  setExportBlobURL(blobURL);
                  if (previewTab && !previewTab.closed) {
                    previewTab.location.href = blobURL;
                  } else {
                    const link = document.createElement("a");
                    link.href = blobURL;
                    link.target = "_blank";
                    link.rel = "noopener noreferrer";
                    link.download = "limitless-hoops-account-data.pdf";
                    link.click();
                  }
                  setEventsPage(1);
                  await reloadEvents(1, categoryFilter);
                }}
              >
                Export Your Data
              </Button>
            </div>
          </div>
          {exportError && (
            <Alert variant="destructive" onDismiss={() => setExportError("")}>
              {exportError}
            </Alert>
          )}
        </CardContent>
      </Card>
    </div>
  );
}

// ─── HouseholdTab ─────────────────────────────────────────────────────────────

function HouseholdTab({ household, fetchHousehold, loading }: { household: Household | null, fetchHousehold: () => void, loading: boolean }) {
  const [isAddGuardianOpen, setIsAddGuardianOpen] = useState(false);
  const [isAddPlayerOpen, setIsAddPlayerOpen] = useState(false);
  const [guardianToEdit, setGuardianToEdit] = useState<HouseholdContact | null>(null);
  const [guardianToRemove, setGuardianToRemove] = useState<HouseholdContact | null>(null);
  const [guardianToVerifyPhone, setGuardianToVerifyPhone] = useState<HouseholdContact | null>(null);
  const [playerToEdit, setPlayerToEdit] = useState<HouseholdPlayer | null>(null);
  const [playerToRemove, setPlayerToRemove] = useState<HouseholdPlayer | null>(null);

  const people = useMemo(() => buildHouseholdPeople(household), [household]);
  const emergencyCandidates = useMemo(
    () => buildEmergencyContactCandidates(household),
    [household],
  );
  const emergencyCandidateMap = useMemo(() => {
    const map = new Map(emergencyCandidates.map((c) => [c.key, c]));
    return map;
  }, [emergencyCandidates]);
  const playerMap = useMemo(() => {
    const map = new Map<string, HouseholdPlayer>();
    for (const p of household?.players || []) {
      map.set(p.id, p);
    }
    return map;
  }, [household]);

  const handleAddPlayerClose = () => {
    setIsAddPlayerOpen(false);
    fetchHousehold();
  };

  const renderPersonRelationshipsSummary = (personType: "user" | "player" | "contact", personId: string) => {
    const rels = getRelationshipsForPerson(household?.relationships, personType, personId);
    if (rels.length === 0) return null;

    return (
      <div className="flex flex-wrap gap-1.5 mt-1.5">
        {rels.map((rel) => {
          const isOutgoing = rel.from_type === personType && rel.from_id === personId;
          const other = isOutgoing
            ? resolveHouseholdPerson(people, rel.to_type, rel.to_id)
            : resolveHouseholdPerson(people, rel.from_type, rel.from_id);
          const label = formatRelationshipLabel(rel.relationship, rel.custom_label);
          const otherName = other?.label || "Member";

          return (
            <Badge key={rel.id} variant="secondary" size="xs">
              {isOutgoing ? `${label} of ${otherName}` : `${otherName} is ${label}`}
            </Badge>
          );
        })}
      </div>
    );
  };

  if (loading) {
    return (
      <div className="space-y-5">
        <Skeleton variant="card" className="h-36" />
        <Skeleton variant="card" className="h-36" />
        <Skeleton variant="card" className="h-32" />
      </div>
    );
  }

  return (
    <div className="space-y-5">
      {/* Primary Account & Notification Contacts */}
      <Card data-setting-id="household-contacts" variant="glass">
        <CardContent className="p-5 space-y-4">
          <div className="flex flex-col sm:flex-row justify-between items-start sm:items-center gap-3">
            <div>
              <div className="flex items-center gap-2 mb-0.5">
                <h2 className="text-base sm:text-lg font-semibold text-white">Notification Contacts</h2>
                <Badge variant="outline" size="xs">
                  {household?.contacts?.length ?? 0}/{MAX_HOUSEHOLD_CONTACTS}
                </Badge>
              </div>
              <p className="text-xs sm:text-sm text-zinc-400">Manage trusted adults and choose which dependents each contact receives updates for.</p>
            </div>
            {(household?.contacts?.length ?? 0) >= MAX_HOUSEHOLD_CONTACTS ? (
              <CustomTooltip content={`Maximum of ${MAX_HOUSEHOLD_CONTACTS} contacts per household reached.`} align="right">
                <span>
                  <Button variant="outline" size="sm" disabled>+ Add contact</Button>
                </span>
              </CustomTooltip>
            ) : (
              <Button variant="outline" size="sm" onClick={() => setIsAddGuardianOpen(true)}>+ Add contact</Button>
            )}
          </div>

          {/* Primary Owner Card */}
          {household?.owner && (
            <ListCard>
              <div>
                <div className="flex flex-wrap items-center gap-2">
                  <p className="text-sm font-semibold text-zinc-100">{household.owner.first_name} {household.owner.last_name}</p>
                  <Badge size="xs">Account owner</Badge>
                  {household.owner.gender && (
                    <Badge variant="outline" size="xs" className="capitalize">
                      {household.owner.gender}
                    </Badge>
                  )}
                </div>
                <p className="text-xs text-zinc-400 mt-0.5">
                  {[
                    household.owner.emails?.find((e) => e.is_primary)?.email || household.owner.emails?.[0]?.email,
                    formatPhone(household.owner.phones?.find((p) => p.is_primary)?.phone || household.owner.phones?.[0]?.phone || ""),
                  ]
                    .filter(Boolean)
                    .join(" • ")}
                </p>
                {household.owner.id && renderPersonRelationshipsSummary("user", household.owner.id)}
              </div>
              <CustomTooltip content="You are the primary account owner." align="right">
                <span>
                  <Button variant="ghost" size="xs" disabled>Remove</Button>
                </span>
              </CustomTooltip>
            </ListCard>
          )}

          {/* Household Contacts */}
          {(household?.contacts || []).map((contact) => {
            const subscribedNames = (contact.player_ids || [])
              .map((pid) => playerMap.get(pid)?.first_name)
              .filter(Boolean);

            return (
              <ListCard key={contact.id}>
                <div className="min-w-0">
                  <div className="flex flex-wrap items-center gap-2">
                    <p className="text-sm font-semibold text-zinc-100">{contact.first_name} {contact.last_name}</p>
                    {contact.gender && (
                      <Badge variant="outline" size="xs" className="capitalize">
                        {contact.gender}
                      </Badge>
                    )}
                    {contact.phone && (
                      <Badge variant={contact.phone_verified ? "success" : "warning"} size="xs">
                        {contact.phone_verified ? "Phone verified" : "Phone unverified"}
                      </Badge>
                    )}
                    {contact.allow_recovery && (
                      <Badge variant="info" size="xs">
                        Recovery contact
                      </Badge>
                    )}
                  </div>
                  {(contact.email || contact.phone) && (
                    <p className="text-xs text-zinc-400 mt-0.5">
                      {[contact.email, contact.phone ? formatPhone(contact.phone) : ""].filter(Boolean).join(" • ")}
                    </p>
                  )}
                  <p className="text-xs text-emerald-400 mt-0.5">
                    {subscribedNames.length > 0
                      ? `Receives updates for ${subscribedNames.join(", ")}`
                      : "Not subscribed to dependent alerts"}
                  </p>
                  {renderPersonRelationshipsSummary("contact", contact.id)}
                </div>
                <div className="flex items-center gap-1.5 shrink-0">
                  {contact.phone && !contact.phone_verified && (
                    <Button variant="outline" size="xs" onClick={() => setGuardianToVerifyPhone(contact)}>
                      Verify phone
                    </Button>
                  )}
                  <Button variant="ghost" size="xs" onClick={() => setGuardianToEdit(contact)}>Edit</Button>
                  <Button variant="ghost-danger" size="xs" onClick={() => setGuardianToRemove(contact)}>Remove</Button>
                </div>
              </ListCard>
            );
          })}
        </CardContent>
      </Card>

      {/* Dependents */}
      <Card data-setting-id="dependents" variant="glass">
        <CardContent className="p-5 space-y-4">
          <div className="flex flex-col sm:flex-row justify-between items-start sm:items-center gap-3">
            <div>
              <h2 className="text-base sm:text-lg font-semibold text-white mb-0.5">Dependents</h2>
              <p className="text-xs sm:text-sm text-zinc-400">Manage the players in your household.</p>
            </div>
            <Button size="sm" onClick={() => setIsAddPlayerOpen(true)}>+ Add player</Button>
          </div>

          {household?.players?.map((dep) => (
            <ListCard key={dep.id}>
              <div className="min-w-0">
                <div className="flex flex-wrap items-center gap-2">
                  <p className="text-sm font-semibold text-zinc-100">{dep.first_name} {dep.last_name}</p>
                  {dep.gender && (
                    <Badge variant="outline" size="xs" className="capitalize">
                      {dep.gender}
                    </Badge>
                  )}
                </div>
                <p className="text-xs text-zinc-400">
                  {dep.graduation_year ? `Graduation Year ${dep.graduation_year}` : "Graduation year not set"}
                </p>
                {dep.emergency_contacts && dep.emergency_contacts.length > 0 ? (
                  <p className="text-[11px] text-zinc-400 mt-1">
                    Emergency contacts:{" "}
                    {[...dep.emergency_contacts]
                      .sort((a, b) => a.priority - b.priority)
                      .map((em) => {
                        const info = emergencyCandidateMap.get(`${em.contact_type}:${em.contact_id}`);
                        return `${em.priority}. ${info?.label || "Contact"}${info?.phone ? ` (${formatPhone(info.phone)})` : ""}`;
                      })
                      .join(" • ")}
                  </p>
                ) : (
                  <p className="text-[11px] text-amber-400 mt-1">
                    Emergency contact required — click Edit to assign.
                  </p>
                )}
                {renderPersonRelationshipsSummary("player", dep.id)}
              </div>
              <div className="flex items-center gap-1.5 shrink-0">
                <Button variant="ghost" size="xs" onClick={() => setPlayerToEdit(dep)}>Edit</Button>
                <Button variant="ghost-danger" size="xs" onClick={() => setPlayerToRemove(dep)}>Remove</Button>
              </div>
            </ListCard>
          ))}
          {(!household?.players || household.players.length === 0) && (
            <EmptyState compact description="No players added yet." />
          )}
        </CardContent>
      </Card>

      <AddGuardianModal
        isOpen={isAddGuardianOpen}
        onClose={() => { setIsAddGuardianOpen(false); fetchHousehold(); }}
        household={household}
      />
      <EditGuardianModal
        isOpen={!!guardianToEdit}
        onClose={() => { setGuardianToEdit(null); fetchHousehold(); }}
        household={household}
        contact={guardianToEdit}
      />
      <RemoveGuardianModal
        isOpen={!!guardianToRemove}
        onClose={() => { setGuardianToRemove(null); fetchHousehold(); }}
        householdId={household?.id}
        contact={guardianToRemove}
      />
      <VerifyHouseholdContactPhoneModal
        isOpen={!!guardianToVerifyPhone}
        onClose={() => { setGuardianToVerifyPhone(null); fetchHousehold(); }}
        householdId={household?.id}
        contact={guardianToVerifyPhone}
      />

      <AddPlayerModal
        isOpen={isAddPlayerOpen}
        onClose={handleAddPlayerClose}
        household={household}
        householdId={household?.id}
      />
      <EditPlayerModal
        isOpen={!!playerToEdit}
        onClose={() => { setPlayerToEdit(null); fetchHousehold(); }}
        household={household}
        householdId={household?.id}
        player={playerToEdit}
      />
      <RemovePlayerModal
        isOpen={!!playerToRemove}
        onClose={() => { setPlayerToRemove(null); fetchHousehold(); }}
        householdId={household?.id}
        player={playerToRemove}
      />
    </div>
  );
}

// ─── BillingTab ───────────────────────────────────────────────────────────────

function BillingTab({ household }: { household: Household | null }) {
  const [stripeAction, setStripeAction] = useState<"upgrade" | "cancel" | null>(null);
  const [loading, setLoading] = useState(false);
  const [billingError, setBillingError] = useState("");

  const handleCheckout = async (planType: string) => {
    setBillingError("");
    const playerId = household?.players?.[0]?.id;
    if (!playerId) {
      setBillingError("Please add a player to your household before upgrading your plan.");
      return;
    }

    setLoading(true);
    try {
      const res = await apiFetch("/api/checkout", {
        method: "POST",
        body: JSON.stringify({
          player_id: playerId,
          plan_type: planType,
        }),
      });

      if (!res.ok) throw new Error("Failed to create checkout session");

      const data = await res.json();
      if (data.url) {
        window.location.href = data.url; // Redirect to Stripe
      }
    } catch (err) {
      console.error(err);
      setBillingError("Error initiating checkout. Please try again.");
    } finally {
      setLoading(false);
    }
  };

  return (
    <Card data-setting-id="personal-info" variant="glass">
      <CardContent className="p-5 space-y-5">
        <div>
          <h2 className="text-base sm:text-lg font-semibold text-white mb-0.5">Subscription &amp; Billing</h2>
          <p className="text-xs sm:text-sm text-zinc-400">Manage your membership plan and payment methods.</p>
        </div>

        {billingError && (
          <Alert variant="destructive" onDismiss={() => setBillingError("")}>
            {billingError}
          </Alert>
        )}

        <Card variant="highlight" padding="default">
          <div className="flex flex-col md:flex-row justify-between items-start md:items-center gap-4">
            <div>
              <h3 className="text-[11px] font-semibold uppercase tracking-wider text-primary mb-1">Current Plan</h3>
              <p className="text-base sm:text-lg font-display font-bold text-white">Player Roster Spot (Early Pricing)</p>
              <p className="text-xs sm:text-sm text-zinc-400 mt-0.5">$100.00 / week (15 Installments) &bull; Next payment Oct 1, 2026</p>
            </div>
            <Button
              variant="outline"
              size="sm"
              loading={loading}
              onClick={() => handleCheckout("player_early_installments")}
              disabled={loading}
              className="w-full md:w-auto"
            >
              {loading ? "Redirecting..." : "Manage plan"}
            </Button>
          </div>
        </Card>

        <div className="pt-3 border-t border-white/[0.08] flex justify-end">
          <Button variant="ghost" size="sm" onClick={() => handleCheckout("volunteer_200_upfront")}>Pay $200 deposit</Button>
        </div>
      </CardContent>

      <StripeMockModal 
        isOpen={!!stripeAction} 
        onClose={() => setStripeAction(null)} 
        action={stripeAction || "upgrade"} 
      />
    </Card>
  );
}

// ─── AdvancedTab ──────────────────────────────────────────────────────────────

function AdvancedTab() {
  const [isDisableOpen, setIsDisableOpen] = useState(false);
  const [isDeleteOpen, setIsDeleteOpen] = useState(false);

  return (
    <Card variant="danger">
      <CardContent className="p-5 space-y-4">
        <div>
          <h2 className="text-base sm:text-lg font-semibold text-red-400 mb-0.5">Danger Zone</h2>
          <p className="text-xs sm:text-sm text-zinc-400">
            Choose whether to temporarily pause access or permanently delete your account after a 14-day safety cooldown.
          </p>
        </div>

        {/* Clear comparison: Disable vs Delete */}
        <div className="grid grid-cols-1 md:grid-cols-2 gap-3 text-xs">
          <div className="rounded-lg border border-amber-500/25 bg-amber-950/15 p-3.5 space-y-1.5">
            <p className="font-semibold text-amber-300">Disable Account (Reversible)</p>
            <ul className="list-disc pl-4 space-y-1 text-zinc-400">
              <li>Signs you out everywhere until you sign back in to reactivate.</li>
              <li>Keeps your profile, dependents, contacts, and active memberships intact.</li>
              <li>Does not cancel membership billing (manage renewals in Subscription &amp; Billing).</li>
            </ul>
          </div>
          <div className="rounded-lg border border-red-500/25 bg-red-950/15 p-3.5 space-y-1.5">
            <p className="font-semibold text-red-300">Delete Account (Permanent after 14-day cooldown)</p>
            <ul className="list-disc pl-4 space-y-1 text-zinc-400">
              <li>Signs you out immediately and gives you 14 days to sign in and cancel.</li>
              <li>Erases personal, dependent, and household data once the cooldown finishes.</li>
              <li>
                <strong className="text-red-200">Voids all memberships permanently</strong> — you cannot get them back without creating a new account and purchasing a new membership.
              </li>
            </ul>
          </div>
        </div>

        <div data-setting-id="advanced-disable-account" className="border border-amber-500/25 bg-amber-950/20 rounded-lg p-4 flex flex-col sm:flex-row justify-between items-start sm:items-center gap-4">
          <div>
            <h3 className="text-sm font-semibold text-zinc-100">Disable Account</h3>
            <p className="text-xs text-zinc-400 mt-0.5 max-w-md">
              Temporarily pause access while keeping your household records and memberships safe. Reactivate anytime by signing back in.
            </p>
          </div>
          <Button variant="warning" size="sm" onClick={() => setIsDisableOpen(true)} className="shrink-0">
            Disable account
          </Button>
        </div>

        <div data-setting-id="advanced-danger" className="border border-red-500/25 bg-red-950/20 rounded-lg p-4 flex flex-col sm:flex-row justify-between items-start sm:items-center gap-4">
          <div>
            <h3 className="text-sm font-semibold text-zinc-100">Delete Account</h3>
            <p className="text-xs text-zinc-400 mt-0.5 max-w-md">
              Starts a 14-day cooldown before permanently erasing your account and voiding all memberships.
            </p>
          </div>
          <Button variant="destructive" size="sm" onClick={() => setIsDeleteOpen(true)} className="shrink-0">
            Delete account
          </Button>
        </div>
      </CardContent>

      <DisableAccountModal isOpen={isDisableOpen} onClose={() => setIsDisableOpen(false)} />
      <DeleteAccountModal isOpen={isDeleteOpen} onClose={() => setIsDeleteOpen(false)} />
    </Card>
  );
}

// ─── Page ─────────────────────────────────────────────────────────────────────

export default function AccountPage() {
  const navigate = useNavigate();
  const [searchParams, setSearchParams] = useSearchParams();
  const activeTab = searchParams.get("tab") || "personal";
  const linkCode = searchParams.get("link_code");
  const focusParam = searchParams.get("focus");
  const setActiveTab = useCallback(
    (tab: string) => setSearchParams({ tab }, { replace: true }),
    [setSearchParams],
  );
  const clearLinkCode = useCallback(() => {
    setSearchParams({ tab: "security" }, { replace: true });
  }, [setSearchParams]);
  const { household, loading, refreshHousehold: fetchHousehold } = useAuth();
  const [globalLinkError, setGlobalLinkError] = useState(() => searchParams.get("error") || "");
  const [searchQuery, setSearchQuery] = useState("");
  const { getFilteredItems, jumpToSetting } = useAccountSettingsSearch(activeTab, setActiveTab);
  const searchResults = getFilteredItems(searchQuery);

  useEffect(() => {
    if (!focusParam) return;
    jumpToSetting({
      id: `focus-${focusParam}`,
      title: focusParam,
      entry: {
        id: `focus-${focusParam}`,
        tabId: activeTab,
        tabLabel: activeTab,
        title: focusParam,
        kind: "section",
        targetId: focusParam,
      },
    });
    const next = new URLSearchParams(searchParams);
    next.delete("focus");
    setSearchParams(next, { replace: true });
  }, [activeTab, focusParam, jumpToSetting, searchParams, setSearchParams]);

  useEffect(() => {
    if (searchParams.get("error")) {
      const next = new URLSearchParams(searchParams);
      next.delete("error");
      if (!next.get("tab")) next.set("tab", "security");
      setSearchParams(next, { replace: true });
    }
  }, [searchParams, setSearchParams]);

  useEffect(() => {
    // Parse OAuth errors from the hash (e.g. legacy fallback)
    if (window.location.hash) {
      const hashParams = new URLSearchParams(window.location.hash.substring(1));
      const error = hashParams.get("error");
      const errorDesc = hashParams.get("error_description");
      if (error || errorDesc) {
        // eslint-disable-next-line react-hooks/set-state-in-effect
        setGlobalLinkError(errorDesc ? decodeURIComponent(errorDesc).replace(/\+/g, " ") : "Failed to link identity.");
        setActiveTab("security");
        window.history.replaceState(null, "", window.location.pathname + window.location.search);
      }
    }
  }, [setActiveTab]);

  return (
    <DashboardLayout>
      {/* Global Error Alert */}
      {globalLinkError && (
        <Alert
          variant="destructive"
          title="Identity Linking Failed"
          onDismiss={() => setGlobalLinkError("")}
          className="mb-8"
        >
          {globalLinkError}
        </Alert>
      )}
      <div className="mb-5 flex flex-col sm:flex-row sm:items-center justify-between gap-3">
        <BackButton
          variant="ghost"
          size="sm"
          label="Back to Dashboard"
          onClick={() => navigate("/dashboard")}
        />
        <div className="w-full sm:max-w-sm">
          <SearchBar
            variant="glass"
            size="sm"
            query={searchQuery}
            onQueryChange={setSearchQuery}
            items={searchResults}
            enableGlobalShortcut
            placeholder="Search settings, contacts, or keywords..."
            ariaLabel="Search Account Settings"
            emptyMessage="No matching settings found."
            onSelect={(item) => {
              setSearchQuery("");
              jumpToSetting(item);
            }}
          />
        </div>
      </div>
      <div className="flex flex-col lg:flex-row gap-6 pb-8">

        {/* Sidebar Nav */}
        <aside className="w-full lg:w-56 shrink-0">
          <div className="sticky top-20">
            <h1 className="text-lg font-display font-bold tracking-tight text-white mb-3 hidden lg:block">Account Settings</h1>

            <Tabs
              items={TABS}
              activeTab={activeTab}
              onTabChange={setActiveTab}
              orientation="responsive"
              variant="sidebar"
              ariaLabel="Account Settings"
            />
          </div>
        </aside>

        {/* Main Content Area */}
        <div id="account-settings-content" className="flex-1 min-w-0">
          <h1 className="text-lg font-display font-bold tracking-tight text-white mb-4 lg:hidden">Account Settings</h1>

          <AccountRecommendationsSection
            onNavigateToSetting={(tabId, settingId, title) =>
              jumpToSetting({
                id: settingId || tabId,
                title: title || tabId,
                entry: {
                  id: settingId || tabId,
                  tabId,
                  tabLabel: tabId,
                  title: title || tabId,
                  kind: "section",
                  targetId: settingId,
                },
              })
            }
          />

          <div key={activeTab} className="lh-enter-up">
            {activeTab === "personal"       && <PersonalInfoTab household={household} />}
            {activeTab === "security"       && <SecurityTab linkCode={linkCode} onClearLinkCode={clearLinkCode} />}
            {activeTab === "household"      && <HouseholdTab household={household} fetchHousehold={fetchHousehold} loading={loading} />}
            {activeTab === "notifications"  && <NotificationsTab />}
            {activeTab === "activity"       && <ActivityTab />}
            {activeTab === "billing"        && <BillingTab household={household} />}
            {activeTab === "advanced"       && <AdvancedTab />}
          </div>
        </div>

      </div>
    </DashboardLayout>
  );
}
