import React, { useState, useEffect } from "react";
import { Alert, Button, Card, CardContent, FormField, PageShell } from "@lh/ui";
import { useNavigate } from "react-router-dom";
import { formatPhone, normalizePhoneForAPI, getDateOfBirthMax } from "@lh/ui/utils";
import { supabase } from "@/lib/supabase";
import { useAuth } from "@/modules/auth/contexts/AuthContext";

export default function OnboardingPage() {
  const navigate = useNavigate();
  const { session, refreshHousehold, signOut } = useAuth();
  const [formData, setFormData] = useState({
    firstName: "",
    lastName: "",
    email: "",
    phoneNumber: "",
    dob: "",
  });

  useEffect(() => {
    if (session?.user) {
      const metadata = session.user.user_metadata || {};
      const fullName = metadata.full_name || metadata.name || "";
      const userEmail = session.user.email || "";
      const userPhone = session.user.phone || "";

      let initialFirstName = "";
      let initialLastName = "";

      if (fullName) {
        const parts = fullName.trim().split(" ");
        initialFirstName = parts[0];
        initialLastName = parts.slice(1).join(" ");
      }

      setFormData((prev) => ({
        ...prev,
        firstName: prev.firstName || initialFirstName,
        lastName: prev.lastName || initialLastName,
        email: prev.email || userEmail,
        phoneNumber: prev.phoneNumber || (userPhone ? formatPhone(userPhone) : ""),
      }));
    }
  }, [session]);

  const [errors, setErrors] = useState<Record<string, string>>({});
  const [isSubmitting, setIsSubmitting] = useState(false);
  const [apiError, setApiError] = useState("");

  const handleChange = (e: React.ChangeEvent<HTMLInputElement>) => {
    const { name, value } = e.target;

    let parsedValue = value;
    if (name === "phoneNumber") {
      parsedValue = formatPhone(value);
    }

    setFormData((prev) => ({ ...prev, [name]: parsedValue }));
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
    const isPhoneOnlyUser = !session?.user?.email && !!session?.user?.phone;
    if (!isPhoneOnlyUser) {
      if (!formData.email.trim() || !formData.email.includes("@")) {
        newErrors.email = "Valid email address is required";
      }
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

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (!validate()) return;

    setIsSubmitting(true);
    setApiError("");

    try {
      const { data: { session } } = await supabase.auth.getSession();
      if (!session) {
        throw new Error("No active session. Please log in again.");
      }

      const response = await fetch("http://localhost:3000/api/households", {
        method: "POST",
        headers: {
          "Content-Type": "application/json",
          "Authorization": `Bearer ${session.access_token}`,
        },
        body: JSON.stringify({
          parent: {
            first_name: formData.firstName,
            last_name: formData.lastName,
            email: formData.email,
            phone: normalizePhoneForAPI(formData.phoneNumber),
            dob: formData.dob,
          },
          players: [],
        }),
      });

      if (!response.ok) {
        let errMsg = "Failed to create household on the server";
        try {
          const resJson = await response.json();
          if (resJson.error) errMsg = resJson.error;
        } catch (e) {
          // Ignore JSON parsing errors
        }
        throw new Error(errMsg);
      }

      await refreshHousehold();
      navigate("/dashboard");
    } catch (err: any) {
      console.error(err);
      setApiError(err.message || "Something went wrong. Please ensure the API is running.");
    } finally {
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

            <FormField
              label="Email Address"
              name="email"
              type="email"
              value={formData.email}
              onChange={handleChange}
              placeholder="parent@example.com"
              error={errors.email}
              disabled={!!session?.user?.email}
              className="h-14 text-base"
            />

            <div className="grid grid-cols-1 gap-6 sm:grid-cols-2">
              <FormField
                label="Phone Number"
                labelExtra="Required for SMS"
                name="phoneNumber"
                type="tel"
                prefixText="+1"
                value={formData.phoneNumber}
                onChange={handleChange}
                placeholder="(555) 000-0000"
                error={errors.phoneNumber}
                disabled={!!session?.user?.phone}
                className="h-14 text-base"
              />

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
    </PageShell>
  );
}
