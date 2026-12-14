import { useEffect, useRef, useState } from "react";
import { useNavigate, useSearchParams } from "react-router-dom";
import {
  Alert,
  BackButton,
  BrandLogo,
  Button,
  Card,
  CardContent,
  FormField,
  LoadingScreen,
  PageShell,
} from "@lh/ui";
import { formatPhone, isValidEmailOrPhone, normalizePhoneForAPI } from "@lh/ui/utils";
import {
  lookupRecoveryOptions,
  redeemRecoveryToken,
  saveTokens,
  startBackupRecovery,
  submitRecoveryRequest,
  verifyBackupRecovery,
  verifyRecoveryCode,
  type RecoveryOption,
} from "@/lib/api";
import { useAuth } from "@/modules/auth/contexts/auth-context";

type RecoveryMethod = "backup" | "code" | "staff";

export default function RecoverAccountPage() {
  const [searchParams] = useSearchParams();
  const navigate = useNavigate();
  const { loadSession } = useAuth();
  const approvedToken = searchParams.get("token");

  const [method, setMethod] = useState<RecoveryMethod>("backup");
  const [tokenError, setTokenError] = useState("");
  const handledTokenRef = useRef(false);

  // Tier 1: Backup Contact + DOB
  const [lookupIdentifier, setLookupIdentifier] = useState("");
  const [options, setOptions] = useState<RecoveryOption[] | null>(null);
  const [lookupMessage, setLookupMessage] = useState("");
  const [selectedOption, setSelectedOption] = useState<RecoveryOption | null>(null);
  const [challengeId, setChallengeId] = useState("");
  const [devSmsCode, setDevSmsCode] = useState("");
  const [otpCode, setOtpCode] = useState("");
  const [ownerDob, setOwnerDob] = useState("");
  const [backupError, setBackupError] = useState("");
  const [backupLoading, setBackupLoading] = useState(false);

  // Tier 2: One-Time Recovery Code
  const [codeIdentifier, setCodeIdentifier] = useState("");
  const [recoveryCode, setRecoveryCode] = useState("");
  const [codeError, setCodeError] = useState("");
  const [codeLoading, setCodeLoading] = useState(false);

  // Tier 3: Staff-Assisted Request
  const [claimedName, setClaimedName] = useState("");
  const [oldIdentifier, setOldIdentifier] = useState("");
  const [newEmail, setNewEmail] = useState("");
  const [contactPhone, setContactPhone] = useState("");
  const [ownerDobClaim, setOwnerDobClaim] = useState("");
  const [dependentDetails, setDependentDetails] = useState("");
  const [notes, setNotes] = useState("");
  const [staffError, setStaffError] = useState("");
  const [staffLoading, setStaffLoading] = useState(false);
  const [ticketResult, setTicketResult] = useState<{ ticketId: string; message: string } | null>(null);

  useEffect(() => {
    if (!approvedToken || handledTokenRef.current) return;
    handledTokenRef.current = true;
    redeemRecoveryToken(approvedToken).then(async (res) => {
      if (!res.ok) {
        setTokenError(res.error);
        return;
      }
      saveTokens(res.data.access_token, res.data.refresh_token);
      await loadSession();
      navigate("/auth/recover/complete", { replace: true });
    });
  }, [approvedToken, loadSession, navigate]);

  if (approvedToken && !tokenError) {
    return <LoadingScreen />;
  }

  const normalizeIdentifierInput = (raw: string) => {
    const trimmed = raw.trim();
    return trimmed.includes("@") ? trimmed : normalizePhoneForAPI(trimmed);
  };

  const handleLookup = async (e: React.FormEvent) => {
    e.preventDefault();
    setBackupError("");
    if (!isValidEmailOrPhone(lookupIdentifier.trim())) {
      setBackupError("Please enter a valid account email address or 10-digit phone number.");
      return;
    }
    setBackupLoading(true);
    const res = await lookupRecoveryOptions(normalizeIdentifierInput(lookupIdentifier));
    setBackupLoading(false);
    if (!res.ok) {
      setBackupError(res.error);
      return;
    }
    setOptions(res.options);
    setLookupMessage(res.message);
    setSelectedOption(res.options[0] ?? null);
  };

  const handleSendBackupOtp = async () => {
    if (!selectedOption) return;
    setBackupError("");
    setBackupLoading(true);
    const res = await startBackupRecovery({
      identifier: normalizeIdentifierInput(lookupIdentifier),
      channel_type: selectedOption.channel_type,
      channel_id: selectedOption.channel_id,
    });
    setBackupLoading(false);
    if (!res.ok) {
      setBackupError(res.error);
      return;
    }
    setChallengeId(res.challenge_id);
    if (res.dev_sms_code) setDevSmsCode(res.dev_sms_code);
  };

  const handleVerifyBackup = async (e: React.FormEvent) => {
    e.preventDefault();
    setBackupError("");
    if (!otpCode.trim() || !ownerDob.trim()) {
      setBackupError("Enter the 6-digit code and the account owner's date of birth.");
      return;
    }
    setBackupLoading(true);
    const res = await verifyBackupRecovery({
      challenge_id: challengeId,
      code: otpCode.trim(),
      owner_dob: ownerDob.trim(),
    });
    if (!res.ok) {
      setBackupLoading(false);
      setBackupError(res.error);
      return;
    }
    saveTokens(res.data.access_token, res.data.refresh_token);
    await loadSession();
    setBackupLoading(false);
    navigate("/auth/recover/complete", { replace: true });
  };

  const handleVerifyRecoveryCode = async (e: React.FormEvent) => {
    e.preventDefault();
    setCodeError("");
    if (!isValidEmailOrPhone(codeIdentifier.trim())) {
      setCodeError("Please enter a valid account email or 10-digit phone number.");
      return;
    }
    if (recoveryCode.replace(/[-\s]/g, "").length < 8) {
      setCodeError("Enter your 8-character recovery code (e.g., ABCD-EFGH).");
      return;
    }
    setCodeLoading(true);
    const res = await verifyRecoveryCode({
      identifier: normalizeIdentifierInput(codeIdentifier),
      recovery_code: recoveryCode.trim(),
    });
    if (!res.ok) {
      setCodeLoading(false);
      setCodeError(res.error);
      return;
    }
    saveTokens(res.data.access_token, res.data.refresh_token);
    await loadSession();
    setCodeLoading(false);
    navigate("/auth/recover/complete", { replace: true });
  };

  const handleSubmitStaffRequest = async (e: React.FormEvent) => {
    e.preventDefault();
    setStaffError("");
    if (!claimedName.trim() || !oldIdentifier.trim() || !newEmail.includes("@")) {
      setStaffError("Full name, previous account email/phone, and a valid new email are required.");
      return;
    }
    setStaffLoading(true);
    const res = await submitRecoveryRequest({
      claimed_name: claimedName.trim(),
      old_identifier: oldIdentifier.trim(),
      new_email: newEmail.trim(),
      contact_phone: contactPhone ? normalizePhoneForAPI(contactPhone) : "",
      owner_dob_claim: ownerDobClaim.trim(),
      dependent_details: dependentDetails.trim(),
      notes: notes.trim(),
    });
    setStaffLoading(false);
    if (!res.ok) {
      setStaffError(res.error);
      return;
    }
    setTicketResult({ ticketId: res.ticket_id, message: res.message });
  };

  return (
    <PageShell maxWidth="md">
      <div className="mb-4 flex items-center justify-between lh-enter-up">
        <BackButton label="Back to login" onClick={() => navigate("/login")} variant="ghost" size="sm" />
        <BrandLogo size="sm" />
      </div>

      <Card variant="glass" className="w-full lh-enter-up" style={{ animationDelay: "50ms" }}>
        <CardContent className="p-5 sm:p-6 space-y-5">
          <div>
            <h1 className="text-lg sm:text-xl font-semibold text-white">Recover Your Account</h1>
            <p className="text-xs sm:text-sm text-zinc-400 mt-1">
              Lost access to your primary email, phone, and linked social logins? Choose a recovery option below.
            </p>
          </div>

          {tokenError && (
            <Alert variant="destructive" onDismiss={() => setTokenError("")}>
              {tokenError}
            </Alert>
          )}

          {/* Method Switcher */}
          <div className="grid grid-cols-3 gap-1.5 rounded-xl border border-white/[0.08] bg-black/30 p-1">
            {(
              [
                { id: "backup", label: "Backup Contact" },
                { id: "code", label: "Recovery Code" },
                { id: "staff", label: "Staff Help" },
              ] as const
            ).map((tab) => (
              <button
                key={tab.id}
                type="button"
                onClick={() => setMethod(tab.id)}
                className={`rounded-lg px-2 py-2 text-xs font-medium transition-colors cursor-pointer ${
                  method === tab.id
                    ? "bg-(--lh-accent) text-white shadow-sm"
                    : "text-zinc-400 hover:text-white"
                }`}
              >
                {tab.label}
              </button>
            ))}
          </div>

          {/* Tier 1: Backup Contact + DOB */}
          {method === "backup" && (
            <div className="space-y-4">
              {backupError && (
                <Alert variant="destructive" onDismiss={() => setBackupError("")}>
                  {backupError}
                </Alert>
              )}

              {!challengeId ? (
                <>
                  <form onSubmit={handleLookup} className="space-y-3">
                    <FormField
                      inputSize="sm"
                      label="Account Email or Phone You Lost Access To"
                      placeholder="parent@example.com or (555) 123-4567"
                      value={lookupIdentifier}
                      onChange={(e) => setLookupIdentifier(e.target.value)}
                      required
                    />
                    <Button type="submit" fullWidth loading={backupLoading}>
                      Find Backup Recovery Channels
                    </Button>
                  </form>

                  {options !== null && (
                    <div className="space-y-3 pt-2 border-t border-white/[0.08]">
                      {options.length === 0 ? (
                        <Alert variant="info">
                          {lookupMessage || "No eligible backup channels found for this account."}{" "}
                          Try a one-time Recovery Code or submit a{" "}
                          <button
                            type="button"
                            onClick={() => setMethod("staff")}
                            className="underline text-white cursor-pointer"
                          >
                            Staff Help request
                          </button>
                          .
                        </Alert>
                      ) : (
                        <>
                          <p className="text-xs font-medium text-zinc-300">
                            Select a verified backup channel:
                          </p>
                          <div className="space-y-2">
                            {options.map((opt) => {
                              const active =
                                selectedOption?.channel_id === opt.channel_id &&
                                selectedOption?.channel_type === opt.channel_type;
                              return (
                                <button
                                  key={`${opt.channel_type}:${opt.channel_id}`}
                                  type="button"
                                  onClick={() => setSelectedOption(opt)}
                                  className={`w-full text-left rounded-lg border px-3.5 py-2.5 transition-colors cursor-pointer ${
                                    active
                                      ? "border-(--lh-accent)/70 bg-(--lh-accent)/15 text-white"
                                      : "border-white/[0.08] bg-white/[0.02] text-zinc-300 hover:border-white/20"
                                  }`}
                                >
                                  <p className="text-xs font-semibold">{opt.label}</p>
                                  <p className="text-xs text-zinc-400 mt-0.5">{opt.masked_target}</p>
                                </button>
                              );
                            })}
                          </div>
                          <Button
                            fullWidth
                            onClick={handleSendBackupOtp}
                            disabled={!selectedOption || backupLoading}
                            loading={backupLoading}
                          >
                            Send 6-Digit Recovery Code
                          </Button>
                        </>
                      )}
                    </div>
                  )}
                </>
              ) : (
                <form onSubmit={handleVerifyBackup} className="space-y-3">
                  <Alert variant="info">
                    We sent a 6-digit code to <strong>{selectedOption?.masked_target}</strong>. Enter it below along
                    with the account owner&apos;s date of birth.
                  </Alert>
                  {devSmsCode && (
                    <Alert variant="info">Dev SMS Preview Code: <strong>{devSmsCode}</strong></Alert>
                  )}
                  <FormField
                    inputSize="sm"
                    label="6-Digit Verification Code"
                    placeholder="123456"
                    value={otpCode}
                    onChange={(e) => setOtpCode(e.target.value)}
                    required
                  />
                  <FormField
                    inputSize="sm"
                    label="Account Owner Date of Birth"
                    type="date"
                    value={ownerDob}
                    onChange={(e) => setOwnerDob(e.target.value)}
                    required
                  />
                  <div className="flex gap-2">
                    <Button
                      type="button"
                      variant="ghost"
                      onClick={() => {
                        setChallengeId("");
                        setOtpCode("");
                        setDevSmsCode("");
                      }}
                    >
                      Back
                    </Button>
                    <Button type="submit" fullWidth loading={backupLoading}>
                      Verify &amp; Restore Access
                    </Button>
                  </div>
                </form>
              )}
            </div>
          )}

          {/* Tier 2: One-Time Recovery Code */}
          {method === "code" && (
            <form onSubmit={handleVerifyRecoveryCode} className="space-y-3.5">
              {codeError && (
                <Alert variant="destructive" onDismiss={() => setCodeError("")}>
                  {codeError}
                </Alert>
              )}
              <FormField
                inputSize="sm"
                label="Account Email or Phone"
                placeholder="parent@example.com or (555) 123-4567"
                value={codeIdentifier}
                onChange={(e) => setCodeIdentifier(e.target.value)}
                required
              />
              <FormField
                inputSize="sm"
                label="One-Time Recovery Code"
                placeholder="XXXX-XXXX"
                value={recoveryCode}
                onChange={(e) => setRecoveryCode(e.target.value.toUpperCase())}
                hint="Use one of the 8 emergency codes you saved from Account Settings."
                required
              />
              <Button type="submit" fullWidth loading={codeLoading}>
                Verify Code &amp; Sign In
              </Button>
            </form>
          )}

          {/* Tier 3: Staff-Assisted Recovery Request */}
          {method === "staff" && (
            <div className="space-y-3.5">
              {staffError && (
                <Alert variant="destructive" onDismiss={() => setStaffError("")}>
                  {staffError}
                </Alert>
              )}

              {ticketResult ? (
                <div className="space-y-3">
                  <Alert variant="success" title={`Request Submitted (${ticketResult.ticketId})`}>
                    {ticketResult.message}
                  </Alert>
                  <Button fullWidth variant="surface" onClick={() => navigate("/login")}>
                    Return to Login
                  </Button>
                </div>
              ) : (
                <form onSubmit={handleSubmitStaffRequest} className="space-y-3">
                  <p className="text-xs text-zinc-400">
                    If you cannot access any backup contact and do not have a recovery code, submit your household
                    details for Limitless Hoops staff verification.
                  </p>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                    <FormField
                      inputSize="sm"
                      label="Account Holder Full Name"
                      value={claimedName}
                      onChange={(e) => setClaimedName(e.target.value)}
                      required
                    />
                    <FormField
                      inputSize="sm"
                      label="Owner Date of Birth"
                      type="date"
                      value={ownerDobClaim}
                      onChange={(e) => setOwnerDobClaim(e.target.value)}
                    />
                  </div>
                  <div className="grid grid-cols-1 sm:grid-cols-2 gap-2.5">
                    <FormField
                      inputSize="sm"
                      label="Previous Email or Phone"
                      placeholder="old@example.com"
                      value={oldIdentifier}
                      onChange={(e) => setOldIdentifier(e.target.value)}
                      required
                    />
                    <FormField
                      inputSize="sm"
                      label="New Accessible Email"
                      type="email"
                      placeholder="new@example.com"
                      value={newEmail}
                      onChange={(e) => setNewEmail(e.target.value)}
                      required
                    />
                  </div>
                  <FormField
                    inputSize="sm"
                    label="Callback Phone Number (Optional)"
                    prefixText="+1"
                    value={contactPhone}
                    onChange={(e) => setContactPhone(formatPhone(e.target.value))}
                  />
                  <FormField
                    inputSize="sm"
                    label="Dependent Name(s) / Team / Billing Info"
                    placeholder="Helps our team confirm your household faster"
                    value={dependentDetails}
                    onChange={(e) => setDependentDetails(e.target.value)}
                  />
                  <FormField
                    inputSize="sm"
                    label="Additional Notes (Optional)"
                    value={notes}
                    onChange={(e) => setNotes(e.target.value)}
                  />
                  <Button type="submit" fullWidth loading={staffLoading}>
                    Submit Recovery Request
                  </Button>
                </form>
              )}
            </div>
          )}
        </CardContent>
      </Card>
    </PageShell>
  );
}
