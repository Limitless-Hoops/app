import React, { useState } from "react";
import { Alert, Button, Card, CardContent, Checkbox, FormField, PageShell } from "@lh/ui";
import { useNavigate } from "react-router-dom";
import { formatPhone, normalizePhoneForAPI, getDateOfBirthMax } from "@lh/ui/utils";
import { apiFetch, getAccessToken } from "@/lib/api";
import { useAuth } from "@/modules/auth/contexts/auth-context";
import { VerifyContactModal } from "@/modules/account/components/modals/VerifyContactModal";

export default function OnboardingPage() {
  const navigate = useNavigate();
  const { session, refreshHousehold, loadSession, signOut } = useAuth();
  const [pulledEmail] = useState(() => (session?.user?.email || "").trim().toLowerCase());
  const [pulledPhone] = useState(
    () =>
      session?.user?.phones?.find((p) => p.is_primary)?.phone ??
      session?.user?.phones?.[0]?.phone ??
      "",
  );
  // The route guard guarantees a session before this page mounts, so the
  // email/phone pre-fill happens once here in the lazy initializer.
  const [formData, setFormData] = useState(() => {
    const primaryPhone =
      session?.user?.phones?.find((p) => p.is_primary)?.phone ??
      session?.user?.phones?.[0]?.phone ??
      "";
    return {
      firstName: session?.user?.first_name || "",
      lastName: session?.user?.last_name || "",
      email: session?.user?.email || "",
      phoneNumber: primaryPhone ? formatPhone(primaryPhone) : "",
      dob: "",
    };
  });

  const [keepPulledEmailAsSecondary, setKeepPulledEmailAsSecondary] = useState(false);
  const [keepPulledPhoneAsSecondary, setKeepPulledPhoneAsSecondary] = useState(false);
  const [verifyQueue, setVerifyQueue] = useState<
    Array<{ id: string; value: string; type: "emails" | "phones"; devCode?: string; helperText: string }>
  >([]);

  // Track validation errors natively in React to replace browser tooltips
  const [errors, setErrors] = useState<Record<string, string>>({});
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [apiError, setApiError] = useState("");

  const normalizedInputEmail = formData.email.trim().toLowerCase();
  const normalizedInputPhone = normalizePhoneForAPI(formData.phoneNumber);
  const emailChangedFromPulled = Boolean(pulledEmail && normalizedInputEmail !== pulledEmail);
  const phoneChangedFromPulled = Boolean(pulledPhone && normalizedInputPhone !== pulledPhone);

  const handleChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const { name, value } = e.target;

    let parsedValue = value;
    if (name === "phoneNumber") {
      parsedValue = formatPhone(value);
    }

    setFormData((prev) => ({ ...prev, [name]: parsedValue }));
    if (name === "email" && parsedValue.trim().toLowerCase() === pulledEmail) {
      setKeepPulledEmailAsSecondary(false);
    } else if (name === "phoneNumber" && normalizePhoneForAPI(parsedValue) === pulledPhone) {
      setKeepPulledPhoneAsSecondary(false);
    }
    if (errors[name]) {
      setErrors((prev) => ({ ...prev, [name]: "" }));
    }
  };

  const validate = () => {
    const newErrors: Record<string, string> = {};
    if (!formData.firstName.trim()) {
      newErrors.firstName = "First name is required";
    }
    if (!formData.lastName.trim()) {
      newErrors.lastName = "Last name is required";
    }
    // Sign-in is email-based, so the email is always required
    if (!formData.email.trim() || !formData.email.includes("@")) {
      newErrors.email = "Valid email address is required";
    }
    if (!formData.phoneNumber.trim()) {
      newErrors.phoneNumber = "Phone number is required";
    }
    if (!formData.dob.trim()) {
      newErrors.dob = "Date of Birth is required";
    }

    setErrors(newErrors);
    return Object.keys(newErrors).length === 0;
  };

  const submitHousehold = async () => {
    setIsSubmitting(true);
    setApiError("");

    try {
      const response = await apiFetch("/api/households", {
        method: "POST",
        body: JSON.stringify({
          parent: {
            first_name: formData.firstName,
            last_name: formData.lastName,
            email: formData.email,
            phone: normalizedInputPhone,
            dob: formData.dob,
            keep_pulled_email_as_secondary: emailChangedFromPulled && keepPulledEmailAsSecondary,
            keep_pulled_phone_as_secondary: phoneChangedFromPulled && keepPulledPhoneAsSecondary,
          },
          players: [],
        }),
      });

      const resJson = await response.json().catch(() => ({}));
      if (!response.ok) {
        throw new Error(resJson.error || "Failed to create household on the server");
      }

      await loadSession();
      await refreshHousehold();
      navigate("/dashboard");
    } catch (err) {
      console.error(err);
      setApiError((err instanceof Error && err.message) || "Something went wrong. Please ensure the API is running.");
    } finally {
      setIsSubmitting(false);
    }
  };

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!validate()) return;

    setIsSubmitting(true);
    setApiError("");

    try {
      if (!getAccessToken()) {
        throw new Error("No active session. Please log in again.");
      }

      const requiresEmailVerify = !pulledEmail || emailChangedFromPulled;
      const requiresPhoneVerify = !pulledPhone || phoneChangedFromPulled;

      if (requiresEmailVerify || requiresPhoneVerify) {
        const prepRes = await apiFetch("/api/households/onboarding/prepare", {
          method: "POST",
          body: JSON.stringify({
            email: formData.email,
            phone: normalizedInputPhone,
            require_email_verify: requiresEmailVerify,
            require_phone_verify: requiresPhoneVerify,
          }),
        });
        const prepJson = await prepRes.json().catch(() => ({}));
        if (!prepRes.ok) {
          throw new Error(prepJson.error || "Failed to prepare contact verification");
        }

        const queue: Array<{
          id: string;
          value: string;
          type: "emails" | "phones";
          devCode?: string;
          helperText: string;
        }> = [];
        const hasEmailStep = Boolean(prepJson.verify_email?.id && prepJson.verify_email?.value);
        const hasPhoneStep = Boolean(prepJson.verify_phone?.id && prepJson.verify_phone?.value);
        const totalSteps = (hasEmailStep ? 1 : 0) + (hasPhoneStep ? 1 : 0);

        if (hasEmailStep) {
          queue.push({
            id: String(prepJson.verify_email.id),
            value: String(prepJson.verify_email.value),
            type: "emails",
            helperText:
              totalSteps > 1
                ? "Step 1 of 2: Verify your new primary email address before completing setup."
                : "Verify your new primary email address to finish setup and keep your account recoverable.",
          });
        }
        if (hasPhoneStep) {
          queue.push({
            id: String(prepJson.verify_phone.id),
            value: String(prepJson.verify_phone.value),
            type: "phones",
            devCode: prepJson.verify_phone.dev_code ? String(prepJson.verify_phone.dev_code) : undefined,
            helperText:
              totalSteps > 1
                ? "Step 2 of 2: Verify your phone number before completing setup."
                : "Verify your phone number to finish setup.",
          });
        }

        if (queue.length > 0) {
          setVerifyQueue(queue);
          setIsSubmitting(false);
          return;
        }
      }

      await submitHousehold();
    } catch (err) {
      console.error(err);
      setApiError((err instanceof Error && err.message) || "Something went wrong. Please ensure the API is running.");
      setIsSubmitting(false);
    }
  };

  return (
    <PageShell maxWidth="md">
      <div className="mb-10 text-center flex flex-col items-center animate-in fade-in slide-in-from-bottom-4 duration-700">
        <h1 className="text-3xl font-extrabold uppercase tracking-tight text-white sm:text-4xl">
          Complete Your Profile
        </h1>
        <p className="mt-3 text-sm text-white/60 sm:text-base font-medium max-w-sm">
          Just a few details before you manage your household and secure a roster spot.
        </p>
      </div>

      <Card variant="glass" className="w-full animate-in fade-in slide-in-from-bottom-6 duration-1000 delay-150 fill-mode-both">
        <CardContent className="p-6 sm:p-8">
          <form onSubmit={handleSubmit} noValidate className="space-y-6">
            <div className="grid grid-cols-1 gap-6 sm:grid-cols-2">
              <FormField
                label="First Name"
                name="firstName"
                value={formData.firstName}
                onChange={handleChange}
                placeholder="e.g. John"
                error={errors.firstName}
                className="h-14 text-base"
              />
              <FormField
                label="Last Name"
                name="lastName"
                value={formData.lastName}
                onChange={handleChange}
                placeholder="e.g. Doe"
                error={errors.lastName}
                className="h-14 text-base"
              />
            </div>

            <div className="space-y-2">
              <FormField
                label="Email Address"
                labelExtra="Primary login"
                name="email"
                type="email"
                value={formData.email}
                onChange={handleChange}
                placeholder="parent@example.com"
                error={errors.email}
                className="h-14 text-base"
              />
              {(!pulledEmail || emailChangedFromPulled) && (
                <p className="text-xs text-white/50">
                  Because you entered a new email address, we will ask you to verify it with a 6-digit code before completing setup.
                </p>
              )}
              {emailChangedFromPulled && (
                <div className="rounded-lg border border-white/10 bg-white/5 px-3 py-2">
                  <Checkbox
                    checked={keepPulledEmailAsSecondary}
                    onChange={(e) => setKeepPulledEmailAsSecondary(e.target.checked)}
                    label={`Add ${pulledEmail} as a secondary contact for notifications`}
                  />
                </div>
              )}
            </div>

            <div className="grid grid-cols-1 gap-6 sm:grid-cols-2">
              <div className="space-y-2">
                <FormField
                  label="Phone Number"
                  labelExtra="Primary contact"
                  name="phoneNumber"
                  type="tel"
                  prefixText="+1"
                  value={formData.phoneNumber}
                  onChange={handleChange}
                  placeholder="(555) 000-0000"
                  error={errors.phoneNumber}
                  className="h-14 text-base"
                />
                {(!pulledPhone || phoneChangedFromPulled) && (
                  <p className="text-xs text-white/50">
                    Because this phone number isn&apos;t yet verified, we will verify it before completing setup.
                  </p>
                )}
                {phoneChangedFromPulled && (
                  <div className="rounded-lg border border-white/10 bg-white/5 px-3 py-2">
                    <Checkbox
                      checked={keepPulledPhoneAsSecondary}
                      onChange={(e) => setKeepPulledPhoneAsSecondary(e.target.checked)}
                      label={`Add ${formatPhone(pulledPhone)} as a secondary contact`}
                    />
                  </div>
                )}
              </div>

              <FormField
                label="Date of Birth"
                name="dob"
                type="date"
                value={formData.dob}
                max={getDateOfBirthMax(18)}
                onChange={handleChange}
                error={errors.dob}
                className="h-14 text-base"
              />
            </div>

            {apiError && <Alert variant="destructive">{apiError}</Alert>}

            <div className="pt-4">
              <Button type="submit" size="lg" disabled={isSubmitting} className="w-full">
                {isSubmitting ? "Completing Setup..." : "Complete Setup"}
              </Button>
            </div>

            <div className="text-center pt-2">
              <Button
                type="button"
                variant="link"
                size="xs"
                onClick={() => signOut().then(() => navigate("/login", { replace: true }))}
                className="text-white/60 hover:text-white underline"
              >
                Sign out and use a different account
              </Button>
            </div>
          </form>
        </CardContent>
      </Card>

      {verifyQueue.length > 0 && (
        <VerifyContactModal
          isOpen
          contactId={verifyQueue[0].id}
          contactValue={verifyQueue[0].value}
          contactType={verifyQueue[0].type}
          helperText={verifyQueue[0].helperText}
          devCode={verifyQueue[0].devCode}
          onSuccess={() => {
            const remaining = verifyQueue.slice(1);
            setVerifyQueue(remaining);
            if (remaining.length === 0) {
              void submitHousehold();
            }
          }}
          onClose={(completed) => {
            if (!completed) {
              setVerifyQueue([]);
            }
          }}
        />
      )}
    </PageShell>
  );
}
