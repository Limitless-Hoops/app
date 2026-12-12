import { useState, useEffect, useCallback } from "react";
import DashboardLayout from "@/modules/dashboard/components/DashboardLayout";
import {
  Alert,
  Badge,
  Button,
  Card,
  CardContent,
  Checkbox,
  CustomTooltip,
  EmptyState,
  FormField,
  Input,
  ListCard,
  Tabs,
} from "@lh/ui";
import { formatPhone, normalizePhoneForAPI, isValidName, getDateOfBirthMax, isValidEmail, isValidPhone } from "@lh/ui/utils";
import { useSearchParams } from "react-router-dom";
import {
  API_BASE,
  apiFetch,
  dismissOAuthLinkResult,
  fetchMyConnections,
  fetchOAuthLinkResult,
  fetchOAuthProviders,
  navigateExternal,
  startProviderConnection,
  type ConnectedAccount,
  type Household,
  type LinkResult,
  type OAuthProviderId,
  type OAuthProviderInfo,
} from "@/lib/api";
import { useAuth } from "@/modules/auth/contexts/auth-context";
import { OAuthProviderIcon } from "@/modules/auth/components/OAuthProviderIcon";

import { DisconnectSocialModal } from "@/modules/account/components/modals/DisconnectSocialModal";
import { SecondaryContactModal } from "@/modules/account/components/modals/SecondaryContactModal";
import { VerifyContactModal } from "@/modules/account/components/modals/VerifyContactModal";
import { AddGuardianModal, RemoveGuardianModal } from "@/modules/account/components/modals/GuardianModals";
import type { GuardianContact } from "@/modules/account/components/modals/GuardianModals";
import { AddPlayerModal, RemovePlayerModal } from "@/modules/account/components/modals/PlayerModals";
import { DeleteAccountModal } from "@/modules/account/components/modals/DeleteAccountModal";
import { StripeMockModal } from "@/modules/account/components/modals/StripeMockModal";

// ─── Constants ───────────────────────────────────────────────────────────────

const TABS = [
  { id: "personal", label: "Personal Information" },
  { id: "security", label: "Login & Security" },
  { id: "household", label: "Household & Contacts" },
  { id: "notifications", label: "Notifications" },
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
    <div className="bg-white p-1.5 rounded-full flex items-center justify-center w-8 h-8 shrink-0 text-black">
      <OAuthProviderIcon provider={provider} className="h-5 w-5" />
    </div>
  );
}

interface NotificationPreference {
  id: string;
  target_type: "email" | "phone";
  target_id: string;
  category: "billing" | "events" | "announcements" | "security";
  enabled: boolean;
  // Joined fields from backend
  contact_value?: string;
  is_primary?: boolean;
}

// ─── Tabs ─────────────────────────────────────────────────────────────────────

function PersonalInfoTab({ household }: { household: Household | null }) {
  const { session, refreshHousehold } = useAuth();
  const primaryUser = household?.owner;

  const [firstName, setFirstName] = useState(primaryUser?.first_name || "");
  const [lastName, setLastName] = useState(primaryUser?.last_name || "");
  const [dob, setDob] = useState(primaryUser?.dob || "");
  const [isSaving, setIsSaving] = useState(false);
  const [saveSuccess, setSaveSuccess] = useState(false);
  const [errorMsg, setErrorMsg] = useState("");
  
  // Form state initializes from the household owner (the route guard
  // guarantees a household before this page mounts) and keeps the values
  // the user just saved — no sync effect needed.

  const firstNameError = firstName && !isValidName(firstName) ? "Name can only contain letters, spaces, hyphens, and apostrophes." : undefined;
  const lastNameError = lastName && !isValidName(lastName) ? "Name can only contain letters, spaces, hyphens, and apostrophes." : undefined;

  const handleSave = async () => {
    if (firstNameError || lastNameError || !firstName || !lastName || !dob) {
      return;
    }
    
    setIsSaving(true);
    setErrorMsg("");
    setSaveSuccess(false);

    try {
      const res = await fetch(`${API_BASE}/api/users/me`, {
        method: "PUT",
        headers: {
          "Content-Type": "application/json",
          "Authorization": `Bearer ${session?.access_token}`
        },
        body: JSON.stringify({
          first_name: firstName,
          last_name: lastName,
          dob: dob
        })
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
    <Card variant="glass">
      <CardContent className="p-6 sm:p-8 space-y-6">
        <div>
          <h2 className="text-xl font-bold text-white mb-1">Personal Information</h2>
          <p className="text-sm text-white/50">Manage your basic profile details.</p>
        </div>

        {errorMsg && <Alert variant="destructive">{errorMsg}</Alert>}

        {saveSuccess && <Alert variant="success">Changes saved successfully!</Alert>}

        <div className="grid gap-6 sm:grid-cols-2">
          <FormField
            label="First Name"
            value={firstName}
            error={firstNameError}
            onChange={(e) => setFirstName(e.target.value)}
            className="bg-white/5 border-white/10 text-white"
          />
          <FormField
            label="Last Name"
            value={lastName}
            error={lastNameError}
            onChange={(e) => setLastName(e.target.value)}
            className="bg-white/5 border-white/10 text-white"
          />
        </div>

        <FormField
          label="Date of Birth"
          type="date"
          value={dob}
          max={getDateOfBirthMax(18)}
          onChange={(e) => setDob(e.target.value)}
          hint="Used to verify you are 18 or older to manage your dependents."
          className="bg-white/5 border-white/10 text-white w-full sm:w-1/2"
        />

        <div className="pt-4 flex justify-end">
          <Button 
            onClick={handleSave} 
            disabled={isSaving || !!firstNameError || !!lastNameError || !firstName || !lastName || !dob}
          >
            {isSaving ? "Saving..." : "Save Changes"}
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
  const [connectingProvider, setConnectingProvider] = useState<string | null>(null);
  const [pendingLinkResult, setPendingLinkResult] = useState<LinkResult | null>(null);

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

  const authHeader: Record<string, string> = session?.access_token
    ? { Authorization: `Bearer ${session.access_token}` }
    : {};

  // ── Fetch contacts & connected accounts ──
  const fetchContacts = useCallback(async () => {
    if (!session?.access_token) return;
    try {
      const [emailRes, phoneRes, conns, providers] = await Promise.all([
        apiFetch("/api/users/me/emails"),
        apiFetch("/api/users/me/phones"),
        fetchMyConnections(),
        fetchOAuthProviders(),
      ]);
      if (emailRes.ok) setEmails(await emailRes.json());
      if (phoneRes.ok) setPhones(await phoneRes.json());
      setConnections(conns);
      if (providers.length > 0) setProviderCatalog(providers);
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
  }, [linkCode, session?.access_token, onClearLinkCode, fetchContacts, loadSession]);

  // ── Email actions ──
  const handleSetPrimaryEmail = async (id: string) => {
    setContactActionError("");
    const res = await fetch(`${API_BASE}/api/users/me/emails/${id}/set-primary`, {
      method: "PUT",
      headers: authHeader,
    });
    if (res.ok) {
      setEmails((prev) => prev.map((e) => ({ ...e, is_primary: e.id === id })));
      await loadSession();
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
      const res = await fetch(`${API_BASE}/api/users/me/emails/${id}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json", ...authHeader },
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
      const res = await fetch(`${API_BASE}/api/users/me/phones/${id}`, {
        method: "PUT",
        headers: { "Content-Type": "application/json", ...authHeader },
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
    const res = await fetch(`${API_BASE}/api/users/me/emails/${id}`, {
      method: "DELETE",
      headers: authHeader,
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
      const res = await fetch(`${API_BASE}/api/users/me/emails`, {
        method: "POST",
        headers: { ...authHeader, "Content-Type": "application/json" },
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
    const res = await fetch(`${API_BASE}/api/users/me/phones/${id}/set-primary`, {
      method: "PUT",
      headers: authHeader,
    });
    if (res.ok) {
      setPhones((prev) => prev.map((p) => ({ ...p, is_primary: p.id === id })));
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
    const res = await fetch(`${API_BASE}/api/users/me/phones/${id}`, {
      method: "DELETE",
      headers: authHeader,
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
      const res = await fetch(`${API_BASE}/api/users/me/phones`, {
        method: "POST",
        headers: { ...authHeader, "Content-Type": "application/json" },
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
    <Card variant="glass">
      <CardContent className="p-6 sm:p-8 space-y-8">
        <div>
          <h2 className="text-xl font-bold text-white mb-1">Login & Security</h2>
          <p className="text-sm text-white/50">Manage your email addresses, phone numbers, and connected accounts.</p>
        </div>

        {contactActionError && (
          <Alert variant="destructive" onDismiss={() => setContactActionError("")}>
            {contactActionError}
          </Alert>
        )}

        {/* ── Email Addresses ── */}
        <div className="space-y-4">
          <div className="border-b border-white/10 pb-2">
            <h3 className="text-sm font-semibold uppercase tracking-wider text-white/80">
              Email Addresses
            </h3>
            <p className="text-xs text-white/45 mt-1">
              Your primary email is your core sign-in address. Secondary emails are for additional notifications and cannot be used to log in to this account.
            </p>
          </div>

          {contactsLoading ? (
            <p className="text-sm text-white/40">Loading...</p>
          ) : (
            <div className="flex flex-col gap-2">
              {emails.map((emailItem) => {
                const isAuthIdentity = emailItem.email === session?.user?.email;
                const canRemove = !emailItem.is_primary && emails.length > 1;
                const canSetPrimary = !emailItem.is_primary && emailItem.is_verified;

                // Build a human-readable reason why Remove is disabled
                const removeDisabledReason = emailItem.is_primary
                  ? "This is your primary email. Edit it directly or set another verified email as primary before removing this one."
                  : emails.length <= 1
                  ? "You must have at least one email on your account."
                  : undefined;

                return (
                  <ListCard key={emailItem.id} className="flex-col sm:flex-col items-stretch sm:items-stretch">
                    <div className="flex flex-col sm:flex-row sm:items-center justify-between w-full gap-3">
                      {/* Left: address + badges */}
                      <div className="flex flex-wrap items-center gap-2 flex-1">
                        {editingEmailId === emailItem.id ? (
                          <div className="flex items-center gap-2 w-full max-w-sm">
                            <Input 
                              value={editEmailValue} 
                              onChange={(e) => setEditEmailValue(e.target.value)}
                              className="h-8 text-sm px-2 bg-black/40 border-white/20 text-white"
                              autoFocus
                              onKeyDown={(e) => { if (e.key === 'Enter') handleSaveEmailEdit(emailItem.id); else if (e.key === 'Escape') setEditingEmailId(null); }}
                            />
                            <Button size="sm" className="h-8" onClick={() => handleSaveEmailEdit(emailItem.id)}>Save</Button>
                            <Button variant="ghost" size="sm" className="h-8 text-white/50 hover:text-white" onClick={() => setEditingEmailId(null)}>Cancel</Button>
                          </div>
                        ) : (
                          <span className="text-sm text-white font-medium">{emailItem.email}</span>
                        )}
                        {emailItem.is_primary && <Badge>PRIMARY</Badge>}
                        {isAuthIdentity && (
                          <CustomTooltip content="You are currently signed in with this email.">
                            <span>
                              <Badge variant="warning" className="cursor-help">Current Session</Badge>
                            </span>
                          </CustomTooltip>
                        )}
                        {!emailItem.is_verified && <Badge variant="warning">Unverified</Badge>}
                      </div>

                      {/* Right: actions */}
                      <div className="flex items-center gap-2 shrink-0">
                        {!emailItem.is_primary && (
                          <Button
                            variant="outline"
                            size="xs"
                            onClick={() => canSetPrimary && handleSetPrimaryEmail(emailItem.id)}
                            disabled={!canSetPrimary}
                            className="border-white/20 hover:bg-white/10 disabled:opacity-30 disabled:cursor-not-allowed"
                          >
                            Set as Primary
                          </Button>
                        )}
                        
                        {!emailItem.is_verified && (
                          <Button
                            variant="outline"
                            size="xs"
                            onClick={() => {
                              void apiFetch(`/api/users/me/emails/${encodeURIComponent(emailItem.id)}/resend`, {
                                method: "POST",
                              });
                              setVerifyContact({ id: emailItem.id, value: emailItem.email, type: "emails" });
                            }}
                            className="border-yellow-500/30 text-yellow-500/80 hover:bg-yellow-500/10 hover:text-yellow-400 hover:border-yellow-500/50"
                          >
                            Verify
                          </Button>
                        )}

                        {editingEmailId !== emailItem.id && (
                          <Button
                            variant="ghost"
                            size="xs"
                            onClick={() => { setEditingEmailId(emailItem.id); setEditEmailValue(emailItem.email); }}
                            className="text-white/40 hover:text-white hover:bg-white/10"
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
                                className="text-white/40 disabled:opacity-30 disabled:cursor-not-allowed"
                              >
                                Remove
                              </Button>
                            </span>
                          </CustomTooltip>
                        ) : (
                          <Button
                            variant="ghost"
                            size="xs"
                            onClick={() => handleRemoveEmail(emailItem.id)}
                            className="text-white/40 hover:text-red-400 hover:bg-red-900/20"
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
            <div className="border border-white/10 rounded-lg p-4 space-y-3 bg-white/5">
              <FormField
                label="New Email Address"
                type="email"
                value={newEmail}
                onChange={(e) => setNewEmail(e.target.value)}
                error={newEmail && !isValidEmail(newEmail) ? "Please enter a valid email address." : undefined}
                className="bg-white/5 border-white/10 text-white"
              />
              {addEmailError && <Alert variant="destructive">{addEmailError}</Alert>}
              <div className="flex gap-2">
                <Button
                  onClick={handleAddEmail}
                  disabled={addEmailLoading || !newEmail || !isValidEmail(newEmail)}
                  className="text-sm"
                >
                  {addEmailLoading ? "Sending..." : "Send Verification"}
                </Button>
                <Button
                  variant="ghost"
                  onClick={() => { setShowAddEmail(false); setNewEmail(""); }}
                  className="text-white/50 hover:text-white text-sm"
                >
                  Cancel
                </Button>
              </div>
            </div>
          ) : (
            emails.length >= 2 ? (
              <p className="text-xs text-white/50 italic">Maximum of 2 emails allowed per account.</p>
            ) : (
              <Button
                variant="outline"
                onClick={() => setShowAddEmail(true)}
                className="border-white/20 hover:bg-white/10 text-sm"
              >
                + Add Email
              </Button>
            )
          )}
        </div>

        {/* ── Phone Numbers ── */}
        <div className="space-y-4">
          <div className="border-b border-white/10 pb-2">
            <h3 className="text-sm font-semibold uppercase tracking-wider text-white/80">
              Phone Numbers
            </h3>
            <p className="text-xs text-white/45 mt-1">
              Your primary phone is kept on file for account security. Secondary phone numbers receive notifications only and cannot be used to sign in.
            </p>
          </div>

          {contactsLoading ? (
            <p className="text-sm text-white/40">Loading...</p>
          ) : (
            <div className="flex flex-col gap-2">
              {phones.map((phoneItem) => {
                // Sign-in is email-only on the self-hosted stack, so no phone
                // number is an auth identity.
                const isAuthIdentity = false;
                const canRemove = !phoneItem.is_primary && phones.length > 1 && !isAuthIdentity;
                const canSetPrimary = !phoneItem.is_primary;

                const removeDisabledReason = phoneItem.is_primary
                  ? "This is your primary phone. Edit it directly or set another phone as primary before removing this one."
                  : phones.length <= 1
                  ? "You must have at least one phone number on your account."
                  : undefined;

                return (
                  <ListCard key={phoneItem.id} className="flex-col sm:flex-col items-stretch sm:items-stretch">
                    <div className="flex flex-col sm:flex-row sm:items-center justify-between w-full gap-3">
                      {/* Left: number + badges */}
                      <div className="flex flex-wrap items-center gap-2 flex-1">
                        {editingPhoneId === phoneItem.id ? (
                          <div className="flex items-center gap-2 w-full max-w-sm">
                            <Input 
                              value={editPhoneValue} 
                              onChange={(e) => setEditPhoneValue(formatPhone(e.target.value))}
                              prefixText="+1"
                              className="h-8 text-sm px-2 bg-black/40 border-white/20 text-white"
                              autoFocus
                              onKeyDown={(e) => { if (e.key === 'Enter') handleSavePhoneEdit(phoneItem.id); else if (e.key === 'Escape') setEditingPhoneId(null); }}
                            />
                            <Button size="sm" className="h-8" onClick={() => handleSavePhoneEdit(phoneItem.id)}>Save</Button>
                            <Button variant="ghost" size="sm" className="h-8 text-white/50 hover:text-white" onClick={() => setEditingPhoneId(null)}>Cancel</Button>
                          </div>
                        ) : (
                          <span className="text-sm text-white font-medium">{formatPhone(phoneItem.phone)}</span>
                        )}
                        {phoneItem.is_primary && <Badge>PRIMARY</Badge>}
                        {isAuthIdentity && (
                          <CustomTooltip content="You are currently signed in with this phone number.">
                            <span>
                              <Badge variant="warning" className="cursor-help">Current Session</Badge>
                            </span>
                          </CustomTooltip>
                        )}
                        {!phoneItem.is_verified && <Badge variant="warning">Unverified</Badge>}
                      </div>

                      {/* Right: actions */}
                      <div className="flex items-center gap-2 shrink-0">
                        {!phoneItem.is_primary && (
                          <Button
                            variant="outline"
                            size="xs"
                            onClick={() => canSetPrimary && handleSetPrimaryPhone(phoneItem.id)}
                            disabled={!canSetPrimary}
                            className="border-white/20 hover:bg-white/10 disabled:opacity-30 disabled:cursor-not-allowed"
                          >
                            Set as Primary
                          </Button>
                        )}
                        
                        {!phoneItem.is_verified && (
                          <Button
                            variant="outline"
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
                            className="border-yellow-500/30 text-yellow-500/80 hover:bg-yellow-500/10 hover:text-yellow-400 hover:border-yellow-500/50"
                          >
                            Verify
                          </Button>
                        )}

                        {editingPhoneId !== phoneItem.id && (
                          <Button
                            variant="ghost"
                            size="xs"
                            onClick={() => { setEditingPhoneId(phoneItem.id); setEditPhoneValue(formatPhone(phoneItem.phone)); }}
                            className="text-white/40 hover:text-white hover:bg-white/10"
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
                                className="text-white/40 disabled:opacity-30 disabled:cursor-not-allowed"
                              >
                                Remove
                              </Button>
                            </span>
                          </CustomTooltip>
                        ) : (
                          <Button
                            variant="ghost"
                            size="xs"
                            onClick={() => handleRemovePhone(phoneItem.id)}
                            className="text-white/40 hover:text-red-400 hover:bg-red-900/20"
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
            <div className="border border-white/10 rounded-lg p-4 space-y-3 bg-white/5">
              <FormField
                label="New Phone Number"
                type="tel" prefixText="+1"
                value={newPhone}
                onChange={(e) => setNewPhone(formatPhone(e.target.value))}
                error={newPhone && !isValidPhone(newPhone) ? "Please enter a valid 10-digit phone number." : undefined}
                className="bg-white/5 border-white/10 text-white"
              />
              {addPhoneError && <Alert variant="destructive">{addPhoneError}</Alert>}
              <div className="flex gap-2">
                <Button
                  onClick={handleAddPhone}
                  disabled={addPhoneLoading || !newPhone || !isValidPhone(newPhone)}
                  className="text-sm"
                >
                  {addPhoneLoading ? "Sending..." : "Send Verification"}
                </Button>
                <Button
                  variant="ghost"
                  onClick={() => { setShowAddPhone(false); setNewPhone(""); }}
                  className="text-white/50 hover:text-white text-sm"
                >
                  Cancel
                </Button>
              </div>
            </div>
          ) : (
            phones.length >= 2 ? (
              <p className="text-xs text-white/50 italic">Maximum of 2 phone numbers allowed per account.</p>
            ) : (
              <Button
                variant="outline"
                onClick={() => setShowAddPhone(true)}
                className="border-white/20 hover:bg-white/10 text-sm"
              >
                + Add Phone
              </Button>
            )
          )}
        </div>

        {/* ── Linked Accounts ── */}
        <div className="space-y-4">
          <h3 className="text-sm font-semibold uppercase tracking-wider text-white/80 border-b border-white/10 pb-2">Linked Accounts</h3>
          <p className="text-xs text-white/50 leading-relaxed max-w-2xl">
            Connect any number of social and email providers for quick sign-in and future sharing integrations. Your primary email and phone keep your account accessible, so linked providers can always be disconnected.
            <strong className="text-white/70 block mt-1">
              Note: Each external account can only be linked to one Limitless Hoops account at a time. When connecting an account that has an email or phone you haven&apos;t saved yet, we will ask if you want to add it as a secondary contact.
            </strong>
          </p>

          <div className="flex flex-col gap-3">
            {PROVIDER_LIST.map(({ id: provider, label: defaultLabel }) => {
              const info = providerCatalog.find((p) => p.id === provider);
              const providerName = info?.label ?? defaultLabel;
              const isConfigured = info?.enabled ?? false;
              const providerConns = connections.filter((c) => c.provider === provider);
              const hasPrimaryEmail = emails.some((e) => e.is_primary);
              const activeLoginConns = connections.filter((c) => c.status === "active" && c.can_login).length;

              if (providerConns.length === 0) {
                return (
                  <ListCard key={provider}>
                    <div className="flex items-center gap-4">
                      <ProviderIconBadge provider={provider} />
                      <div>
                        <p className="font-semibold text-white">{providerName}</p>
                        <p className="text-xs text-white/30">
                          {isConfigured ? "Not Connected" : "Not Configured on Server"}
                        </p>
                      </div>
                    </div>
                    <Button
                      variant="outline"
                      disabled={!isConfigured || connectingProvider === provider}
                      onClick={() => handleConnectProvider(provider, ["sign_in"])}
                      className="border-white/20 hover:bg-white/10 disabled:opacity-40 disabled:cursor-not-allowed"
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
                const disconnectDisabled = !hasPrimaryEmail && activeLoginConns <= 1;
                const unsavedEmail =
                  conn.email && !emails.some((e) => e.email.toLowerCase() === conn.email!.toLowerCase())
                    ? conn.email
                    : undefined;
                const unsavedPhone =
                  conn.phone && !phones.some((p) => p.phone === conn.phone)
                    ? conn.phone
                    : undefined;

                return (
                  <ListCard key={conn.id} className="flex-col sm:flex-row sm:items-center gap-4">
                    <div className="flex items-center gap-4">
                      <ProviderIconBadge provider={provider} />
                      <div>
                        <p className="font-semibold text-white">{providerName}</p>
                        <div className="flex flex-col mt-1 gap-1">
                          <div className="flex flex-wrap items-center gap-1.5">
                            <Badge variant={conn.status === "active" ? "success" : "warning"} size="sm" dot className="w-fit">
                              {conn.status === "active" ? "Connected" : "Needs Re-auth"}
                            </Badge>
                            {conn.capabilities.map((cap) => (
                              <Badge key={cap} size="sm" variant="default">
                                {CAPABILITY_LABELS[cap] ?? cap}
                              </Badge>
                            ))}
                          </div>
                          {detail && <p className="text-[11px] text-white/50">{detail}</p>}
                        </div>
                      </div>
                    </div>

                    <div className="flex flex-wrap items-center gap-2 sm:ml-auto">
                      {(unsavedEmail || unsavedPhone) && (
                        <Button
                          variant="outline"
                          size="sm"
                          onClick={() =>
                            setPendingLinkResult({
                              connection: conn,
                              suggested_email: unsavedEmail,
                              suggested_email_verified: conn.email_verified,
                              suggested_phone: unsavedPhone,
                            })
                          }
                          className="border-white/20 hover:bg-white/10"
                        >
                          Add Secondary Contact
                        </Button>
                      )}
                      {isConfigured && conn.status !== "active" && (
                        <Button
                          variant="outline"
                          size="sm"
                          disabled={connectingProvider === provider}
                          onClick={() => handleConnectProvider(provider, ["sign_in"])}
                          className="border-white/20 hover:bg-white/10"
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
                              disabled
                              className="border-white/20 disabled:opacity-40 disabled:cursor-not-allowed"
                            >
                              Disconnect
                            </Button>
                          </span>
                        </CustomTooltip>
                      ) : (
                        <Button
                          variant="outline"
                          onClick={() => {
                            setDisconnectTarget({ id: conn.id, provider, label });
                            setIsDisconnectOpen(true);
                          }}
                          className="border-white/20 hover:bg-red-900/30 hover:text-red-400 hover:border-red-900/50"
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
      </CardContent>

      <DisconnectSocialModal
        isOpen={isDisconnectOpen}
        onClose={() => setIsDisconnectOpen(false)}
        connectionId={disconnectTarget?.id}
        provider={disconnectTarget?.provider || ""}
        accountLabel={disconnectTarget?.label}
        onSuccess={() => {
          fetchContacts();
          loadSession();
        }}
      />
      <SecondaryContactModal
        isOpen={Boolean(pendingLinkResult)}
        linkResult={pendingLinkResult}
        onClose={() => setPendingLinkResult(null)}
        onSuccess={() => {
          fetchContacts();
          loadSession();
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
          }}
        />
      )}
    </Card>
  );
}

// ─── NotificationsTab ─────────────────────────────────────────────────────────

const NOTIFICATION_CATEGORIES: { key: NotificationPreference["category"]; label: string }[] = [
  { key: "billing", label: "Billing" },
  { key: "events", label: "Events" },
  { key: "announcements", label: "Announcements" },
  { key: "security", label: "Security" },
];

function NotificationsTab() {
  const { session } = useAuth();
  
  const [preferences, setPreferences] = useState<NotificationPreference[]>([]);
  const [notifLoading, setNotifLoading] = useState(false);

  const authHeader: Record<string, string> = session?.access_token
    ? { Authorization: `Bearer ${session.access_token}` }
    : {};

  useEffect(() => {
    const fetchPreferences = async () => {
      if (!session?.access_token) return;
      setNotifLoading(true);
      try {
        const res = await fetch(`${API_BASE}/api/users/me/notifications`, {
          headers: authHeader,
        });
        if (res.ok) setPreferences(await res.json());
      } catch (err) {
        console.error("Failed to fetch notification preferences:", err);
      } finally {
        setNotifLoading(false);
      }
    };
    fetchPreferences();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [session?.access_token]);

  const handleToggle = async (pref: NotificationPreference) => {
    // Security notifications on the primary contact cannot be disabled
    if (pref.category === "security" && pref.is_primary) return;

    const newEnabled = !pref.enabled;
    // Optimistic update
    setPreferences((prev) =>
      prev.map((p) => (p.id === pref.id ? { ...p, enabled: newEnabled } : p))
    );

    try {
      await fetch(`${API_BASE}/api/users/me/notifications/${pref.id}`, {
        method: "PUT",
        headers: { ...authHeader, "Content-Type": "application/json" },
        body: JSON.stringify({ enabled: newEnabled }),
      });
    } catch (err) {
      console.error("Failed to update preference:", err);
      // Revert on error
      setPreferences((prev) =>
        prev.map((p) => (p.id === pref.id ? { ...p, enabled: pref.enabled } : p))
      );
    }
  };

  // Deduplicate contact IDs preserving order
  const contactIds = Array.from(new Set(preferences.map((p) => p.target_id)));

  // Multi-guardian households aren't in the current schema (a household
  // has one owner plus players), so this list is always empty for now.
  const otherGuardians: { id: string; first_name?: string; last_name?: string }[] = [];

  return (
    <div className="space-y-8">
      {/* Section 1 — My Notification Preferences */}
      <Card variant="glass">
        <CardContent className="p-6 sm:p-8 space-y-6">
          <div>
            <h2 className="text-xl font-bold text-white mb-1">My Notification Preferences</h2>
            <p className="text-sm text-white/50">
              Choose which notifications each of your contacts receives.
            </p>
          </div>

          {notifLoading ? (
            <p className="text-sm text-white/40">Loading preferences...</p>
          ) : contactIds.length === 0 ? (
            <EmptyState
              compact
              description="No notification preferences found. Add emails or phone numbers in Login & Security."
            />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full text-sm">
                <thead>
                  <tr className="border-b border-white/10">
                    <th className="text-left text-white/60 font-medium pb-3 pr-4 w-1/3">Contact</th>
                    {NOTIFICATION_CATEGORIES.map((cat) => (
                      <th key={cat.key} className="text-center text-white/60 font-medium pb-3 px-2">
                        {cat.label}
                      </th>
                    ))}
                  </tr>
                </thead>
                <tbody>
                  {contactIds.map((contactId) => {
                    const contactPrefs = preferences.filter((p) => p.target_id === contactId);
                    const sample = contactPrefs[0];
                    const contactLabel = sample?.contact_value ?? contactId;
                    const isPrimary = sample?.is_primary ?? false;

                    return (
                      <tr key={contactId} className="border-b border-white/5 last:border-0">
                        <td className="py-4 pr-4">
                          <div className="flex flex-wrap items-center gap-2">
                            <span className="text-white font-medium">{contactLabel}</span>
                            {isPrimary && <Badge size="sm">PRIMARY</Badge>}
                          </div>
                        </td>
                        {NOTIFICATION_CATEGORIES.map((cat) => {
                          const pref = contactPrefs.find((p) => p.category === cat.key);
                          const isSecurityPrimary = cat.key === "security" && isPrimary;

                          return (
                            <td key={cat.key} className="py-4 px-2 text-center">
                              {isSecurityPrimary ? (
                                <CustomTooltip content="Cannot disable security notifications on your primary contact." align="right">
                                  <span className="text-lg cursor-help">
                                    
                                  </span>
                                </CustomTooltip>
                              ) : pref ? (
                                <div className="inline-flex items-center justify-center">
                                  <Checkbox
                                    checked={pref.enabled}
                                    onChange={() => handleToggle(pref)}
                                    aria-label={`${cat.label} notifications for ${contactLabel}`}
                                  />
                                </div>
                              ) : (
                                <span className="text-white/20">—</span>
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
      <Card variant="glass">
        <CardContent className="p-6 sm:p-8 space-y-6">
          <div>
            <h2 className="text-xl font-bold text-white mb-1">Household Contacts</h2>
            <p className="text-sm text-white/50">
              Other guardians manage their own notification preferences independently.
            </p>
          </div>

          {otherGuardians.length === 0 ? (
            <EmptyState compact description="No other guardians in this household." />
          ) : (
            <div className="flex flex-col gap-3">
              {otherGuardians.map((user) => (
                <ListCard key={user.id}>
                  <div>
                    <p className="font-semibold text-white">
                      {user.first_name} {user.last_name}
                    </p>
                    <p className="text-xs text-white/40 mt-0.5">
                      Manages their own notification preferences.
                    </p>
                  </div>
                </ListCard>
              ))}
            </div>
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
  const [guardianToRemove, setGuardianToRemove] = useState<GuardianContact | null>(null);
  const [playerToRemove, setPlayerToRemove] = useState<string | null>(null);

  const handleAddPlayerClose = () => {
    setIsAddPlayerOpen(false);
    fetchHousehold(); // Refresh data!
  };

  if (loading) {
    return <div className="text-white">Loading household data...</div>;
  }

  return (
    <div className="space-y-8">
      {/* Primary Account & Notification Contacts */}
      <Card variant="glass">
        <CardContent className="p-6 sm:p-8 space-y-6">
          <div className="flex flex-col sm:flex-row justify-between items-start sm:items-center gap-4">
            <div>
              <h2 className="text-xl font-bold text-white mb-1">Notification Contacts</h2>
              <p className="text-sm text-white/50">Manage who receives updates for your dependents.</p>
            </div>
            <Button variant="outline" onClick={() => setIsAddGuardianOpen(true)} className="border-white/20 hover:bg-white/10">+ Add Contact</Button>
          </div>

          {/* Primary Owner Card */}
          {household?.owner && (
            <ListCard>
              <div>
                <div className="flex items-center gap-2">
                  <p className="font-semibold text-white">{household.owner.first_name} {household.owner.last_name}</p>
                  <Badge size="sm">ACCOUNT OWNER</Badge>
                </div>
                <p className="text-xs text-white/50 mt-0.5">
                  {household.owner.emails?.find((e) => e.is_primary)?.email || household.owner.emails?.[0]?.email} &bull; {formatPhone(household.owner.phones?.find((p) => p.is_primary)?.phone || household.owner.phones?.[0]?.phone || "")}
                </p>
              </div>
              <CustomTooltip content="You are the primary account owner." align="right">
                <span>
                  <Button variant="ghost" size="xs" disabled className="text-white/40 disabled:opacity-30 disabled:cursor-not-allowed">Remove</Button>
                </span>
              </CustomTooltip>
            </ListCard>
          )}

          {/* Secondary Contacts */}
          {household?.players?.flatMap((p) => p.contacts?.map((c) => ({ ...c, playerName: p.first_name })) || []).map((contact) => (
            <ListCard key={contact.id}>
              <div>
                <div className="flex items-center gap-2">
                  <p className="font-semibold text-white">{contact.first_name} {contact.last_name}</p>
                  <Badge variant="secondary" size="sm">{contact.relationship}</Badge>
                </div>
                <p className="text-xs text-white/50 mt-0.5">
                  {contact.email} &bull; {formatPhone(contact.phone || "")}
                </p>
                <p className="text-xs text-emerald-400 mt-1">Receives updates for {contact.playerName}</p>
              </div>
              <Button variant="ghost" size="xs" onClick={() => setGuardianToRemove(contact)} className="text-white/40 hover:text-red-400 hover:bg-red-900/20">Remove</Button>
            </ListCard>
          ))}
        </CardContent>
      </Card>

      {/* Dependents */}
      <Card variant="glass">
        <CardContent className="p-6 sm:p-8 space-y-6">
          <div className="flex flex-col sm:flex-row justify-between items-start sm:items-center gap-4">
            <div>
              <h2 className="text-xl font-bold text-white mb-1">Dependents</h2>
              <p className="text-sm text-white/50">Manage the players in your household.</p>
            </div>
            <Button onClick={() => setIsAddPlayerOpen(true)}>+ Add Player</Button>
          </div>

          {household?.players?.map((dep) => (
            <ListCard key={dep.id}>
              <div>
                <p className="font-semibold text-white">{dep.first_name} {dep.last_name}</p>
                <p className="text-xs text-white/50">Graduation Year {dep.graduation_year}</p>
              </div>
              <Button variant="ghost" onClick={() => setPlayerToRemove(dep.first_name)} className="text-white/40 hover:text-red-400 hover:bg-red-900/20">Remove</Button>
            </ListCard>
          ))}
          {(!household?.players || household.players.length === 0) && (
            <EmptyState compact description="No players added yet." />
          )}
        </CardContent>
      </Card>

      <AddGuardianModal isOpen={isAddGuardianOpen} onClose={() => { setIsAddGuardianOpen(false); fetchHousehold(); }} players={household?.players || []} />
      <RemoveGuardianModal isOpen={!!guardianToRemove} onClose={() => setGuardianToRemove(null)} contact={guardianToRemove} />
      
      <AddPlayerModal isOpen={isAddPlayerOpen} onClose={handleAddPlayerClose} householdId={household?.id} />
      <RemovePlayerModal isOpen={!!playerToRemove} onClose={() => setPlayerToRemove(null)} playerName={playerToRemove || ""} />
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
      const res = await fetch(`${API_BASE}/api/checkout`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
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
    <Card variant="glass">
      <CardContent className="p-6 sm:p-8 space-y-6">
        <div>
          <h2 className="text-xl font-bold text-white mb-1">Subscription & Billing</h2>
          <p className="text-sm text-white/50">Manage your membership plan and payment methods.</p>
        </div>

        {billingError && (
          <Alert variant="destructive" onDismiss={() => setBillingError("")}>
            {billingError}
          </Alert>
        )}

        <div className="bg-linear-to-r from-primary/20 to-transparent border border-primary/30 rounded-lg p-6">
          <div className="flex flex-col md:flex-row justify-between items-start md:items-center gap-6">
            <div>
              <h3 className="text-sm font-bold uppercase tracking-widest text-primary mb-1">Current Plan</h3>
              <p className="text-2xl font-extrabold text-white">Player Roster Spot (Early Pricing)</p>
              <p className="text-sm text-white/60 mt-1">$100.00 / week (15 Installments) &bull; Next payment Oct 1, 2026</p>
            </div>
            <Button 
              variant="outline" 
              onClick={() => handleCheckout("player_early_installments")} 
              disabled={loading}
              className="w-full md:w-auto border-white/20 hover:bg-white/10"
            >
              {loading ? "Redirecting..." : "Manage Plan"}
            </Button>
          </div>
        </div>

        <div className="pt-4 border-t border-white/10 flex justify-end">
          <Button variant="ghost" onClick={() => handleCheckout("volunteer_200_upfront")} className="text-white/40 hover:text-white hover:bg-white/5">Pay $200 Deposit</Button>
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
  const [isDeleteOpen, setIsDeleteOpen] = useState(false);

  return (
    <Card variant="danger">
      <CardContent className="p-6 sm:p-8 space-y-6">
        <div>
          <h2 className="text-xl font-bold text-red-500 mb-1">Danger Zone</h2>
          <p className="text-sm text-white/50">Irreversible and destructive actions.</p>
        </div>

        <div className="border border-red-900/50 bg-red-950/20 rounded-lg p-6 flex flex-col sm:flex-row justify-between items-start sm:items-center gap-4">
          <div>
            <h3 className="font-semibold text-white">Delete Account</h3>
            <p className="text-xs text-white/50 mt-1 max-w-md">
              This action will permanently delete your account and archive all dependent data. You will immediately lose access to the platform.
            </p>
          </div>
          <Button variant="destructive" onClick={() => setIsDeleteOpen(true)} className="whitespace-nowrap shrink-0">Delete Account</Button>
        </div>
      </CardContent>

      <DeleteAccountModal isOpen={isDeleteOpen} onClose={() => setIsDeleteOpen(false)} />
    </Card>
  );
}

// ─── Page ─────────────────────────────────────────────────────────────────────

export default function AccountPage() {
  const [searchParams, setSearchParams] = useSearchParams();
  const activeTab = searchParams.get("tab") || "personal";
  const linkCode = searchParams.get("link_code");
  const setActiveTab = useCallback(
    (tab: string) => setSearchParams({ tab }, { replace: true }),
    [setSearchParams],
  );
  const clearLinkCode = useCallback(() => {
    setSearchParams({ tab: "security" }, { replace: true });
  }, [setSearchParams]);
  const { household, loading, refreshHousehold: fetchHousehold } = useAuth();
  const [globalLinkError, setGlobalLinkError] = useState(() => searchParams.get("error") || "");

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
      <div className="flex flex-col lg:flex-row gap-8 pb-12">

        {/* Sidebar Nav */}
        <aside className="w-full lg:w-64 shrink-0">
          <div className="sticky top-24">
            <h1 className="text-2xl font-bold tracking-tight text-white uppercase mb-6 hidden lg:block">Account Settings</h1>

            <Tabs
              items={TABS}
              activeTab={activeTab}
              onTabChange={setActiveTab}
              orientation="responsive"
              ariaLabel="Account Settings"
            />
          </div>
        </aside>

        {/* Main Content Area */}
        <div className="flex-1 min-w-0">
          <h1 className="text-2xl font-bold tracking-tight text-white uppercase mb-6 lg:hidden">Account Settings</h1>

          <div key={activeTab} className="animate-in fade-in slide-in-from-bottom-4 duration-300">
            {activeTab === "personal"       && <PersonalInfoTab household={household} />}
            {activeTab === "security"       && <SecurityTab linkCode={linkCode} onClearLinkCode={clearLinkCode} />}
            {activeTab === "household"      && <HouseholdTab household={household} fetchHousehold={fetchHousehold} loading={loading} />}
            {activeTab === "notifications"  && <NotificationsTab />}
            {activeTab === "billing"        && <BillingTab household={household} />}
            {activeTab === "advanced"       && <AdvancedTab />}
          </div>
        </div>

      </div>
    </DashboardLayout>
  );
}
