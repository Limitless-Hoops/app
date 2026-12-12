import { useState } from "react";
import { Alert, Dialog } from "@lh/ui";
import VerifyCodeForm from "@/modules/auth/components/VerifyCodeForm";
import { apiFetch } from "@/lib/api";

interface VerifyContactModalProps {
  isOpen: boolean;
  onClose: (completed?: boolean) => void;
  contactId: string;
  contactValue: string;
  contactType: "emails" | "phones";
  helperText?: string;
  devCode?: string;
  onSuccess: () => void;
}

export function VerifyContactModal(props: VerifyContactModalProps) {
  if (!props.isOpen) return null;
  return (
    <VerifyContactModalInner
      key={`${props.contactType}:${props.contactId}:${props.contactValue}`}
      {...props}
    />
  );
}

function VerifyContactModalInner({
  isOpen,
  onClose,
  contactId,
  contactValue,
  contactType,
  helperText,
  devCode,
  onSuccess,
}: VerifyContactModalProps) {
  const [isVerifying, setIsVerifying] = useState(false);
  const [isResending, setIsResending] = useState(false);
  const [errorMsg, setErrorMsg] = useState("");
  const [resendSuccess, setResendSuccess] = useState(false);
  const [liveDevCode, setLiveDevCode] = useState(devCode || "");

  const handleVerify = async (code: string) => {
    setIsVerifying(true);
    setErrorMsg("");
    setResendSuccess(false);

    try {
      const res = await apiFetch(`/api/users/me/${contactType}/${contactId}/verify`, {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ code }),
      });
      
      if (!res.ok) {
        const data = await res.json();
        throw new Error(data.error || "Verification failed");
      }
      
      onSuccess();
      onClose(true);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Verification failed");
    } finally {
      setIsVerifying(false);
    }
  };

  const handleResend = async () => {
    setIsResending(true);
    setErrorMsg("");
    setResendSuccess(false);

    try {
      const res = await apiFetch(`/api/users/me/${contactType}/${contactId}/resend`, {
        method: "POST",
      });
      const data = await res.json().catch(() => ({}));
      if (!res.ok) {
        throw new Error(data.error || "Failed to resend code");
      }
      if (typeof data.dev_sms_code === "string" && data.dev_sms_code) {
        setLiveDevCode(data.dev_sms_code);
      }
      
      setResendSuccess(true);
    } catch (err) {
      setErrorMsg(err instanceof Error ? err.message : "Failed to resend code");
    } finally {
      setIsResending(false);
    }
  };

  return (
    <Dialog isOpen={isOpen} onClose={() => onClose(false)}>
      <div className="flex flex-col gap-3.5">
        {helperText && (
          <p className="text-xs text-zinc-400 text-center bg-white/[0.03] border border-white/[0.08] rounded-lg px-3 py-2">
            {helperText}
          </p>
        )}
        {contactType === "phones" && liveDevCode && (
          <div className="rounded-lg border border-emerald-500/30 bg-emerald-500/10 px-3 py-2 text-center space-y-0.5">
            <p className="text-[11px] font-semibold uppercase tracking-wider text-emerald-300">
              Simulated SMS (Free Dev Mode)
            </p>
            <p className="text-xs text-zinc-200">
              Twilio is not configured, so no SMS cost is incurred. Your test code is{" "}
              <span className="font-mono font-bold text-white tracking-widest select-all">
                {liveDevCode}
              </span>
            </p>
          </div>
        )}
        {errorMsg && <Alert variant="destructive">{errorMsg}</Alert>}
        {resendSuccess && <Alert variant="success">Code resent successfully.</Alert>}
        <VerifyCodeForm 
          identifier={contactValue} 
          onVerify={handleVerify} 
          onResend={handleResend}
          loading={isVerifying}
        />
        {isResending && <p className="text-xs text-zinc-400 text-center">Sending new code...</p>}
      </div>
    </Dialog>
  );
}
