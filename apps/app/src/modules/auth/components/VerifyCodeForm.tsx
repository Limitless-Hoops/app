import { useState, useEffect } from "react";
import { Button, OtpInput } from "@lh/ui";
import { formatPhone } from "@lh/ui/utils";

interface VerifyCodeFormProps {
  identifier: string;
  devCode?: string;
  onVerify: (code: string) => void;
  onResend?: () => void;
  onCancel?: () => void;
  cancelLabel?: string;
  loading?: boolean;
}

const PhoneIcon = () => (
  <svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 24 24"
    fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <path d="M22 16.92v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07A19.5 19.5 0 0 1 4.69 12 19.79 19.79 0 0 1 1.62 3.44 2 2 0 0 1 3.6 1.27h3a2 2 0 0 1 2 1.72c.127.96.361 1.903.7 2.81a2 2 0 0 1-.45 2.11L7.91 8.96a16 16 0 0 0 6.13 6.13l.96-.96a2 2 0 0 1 2.11-.45c.907.339 1.85.573 2.81.7A2 2 0 0 1 22 16.92z" />
  </svg>
);

const EmailIcon = () => (
  <svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 24 24"
    fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <rect width="20" height="16" x="2" y="4" rx="2" />
    <path d="m22 7-8.97 5.7a1.94 1.94 0 0 1-2.06 0L2 7" />
  </svg>
);

export default function VerifyCodeForm({
  identifier,
  devCode,
  onVerify,
  onResend,
  onCancel,
  cancelLabel = "Cancel",
  loading,
}: VerifyCodeFormProps) {
  const [code, setCode] = useState("");
  const [cooldown, setCooldown] = useState(60);

  const isPhone = !identifier.includes("@");
  const displayIdentifier = isPhone
    ? /^\+1\d{10}$/.test(identifier)
      ? `+1 ${formatPhone(identifier)}`
      : identifier
    : identifier;

  useEffect(() => {
    if (cooldown <= 0) return;
    const timer = setInterval(() => {
      setCooldown((c) => c - 1);
    }, 1000);
    return () => clearInterval(timer);
  }, [cooldown]);

  const handleVerify = () => {
    onVerify(code);
  };

  const handleResendClick = () => {
    if (cooldown > 0 || !onResend) return;
    onResend();
    setCooldown(60);
  };


  return (
    <div className="text-center w-full">
      <div className="mx-auto mb-4 flex h-11 w-11 items-center justify-center rounded-full bg-white/[0.05] border border-white/[0.1] text-zinc-100">
        {isPhone ? <PhoneIcon /> : <EmailIcon />}
      </div>

      <h1 className="mb-1.5 text-xl font-display font-bold tracking-tight text-white">
        {isPhone ? "Check your phone" : "Check your inbox"}
      </h1>
      <p className="mb-5 text-xs sm:text-sm text-zinc-400">
        We sent a 6-digit code to{" "}
        <span className="font-medium text-zinc-100 mt-0.5 block">{displayIdentifier}</span>
      </p>

      {devCode && (
        <div className="mb-4 rounded-xl border border-amber-500/25 bg-amber-500/10 px-3.5 py-2.5 text-left text-xs text-amber-200">
          <div className="text-[10px] font-semibold uppercase tracking-wider text-amber-300/90">
            Simulated SMS (Dev Mode)
          </div>
          <p className="mt-0.5 text-amber-100/90">
            Verification code:{" "}
            <code className="font-mono font-bold tracking-wider text-amber-200">{devCode}</code>
          </p>
        </div>
      )}

      <form
        onSubmit={(e) => {
          e.preventDefault();
          if (code.length >= 6 && !loading) {
            handleVerify();
          }
        }}
      >
        <OtpInput
          value={code}
          onChange={setCode}
          disabled={loading}
          className="mb-5"
        />

        <Button
          type="submit"
          fullWidth
          loading={loading}
          disabled={code.length < 6 || loading}
        >
          {loading ? "Verifying..." : "Verify code"}
        </Button>
      </form>

      <div className="mt-5 text-xs sm:text-sm text-zinc-500">
        Didn't receive it?{" "}
        {cooldown > 0 ? (
          <span className="text-zinc-500 tabular-nums">Resend in {cooldown}s</span>
        ) : (
          <Button
            type="button"
            variant="link"
            size="xs"
            onClick={handleResendClick}
            disabled={!onResend}
            className="text-zinc-200 hover:text-white underline p-0 h-auto min-h-0"
          >
            Click to resend
          </Button>
        )}
      </div>

      {onCancel && (
        <div className="mt-4 pt-4 border-t border-white/[0.06]">
          <Button
            type="button"
            variant="ghost"
            size="sm"
            fullWidth
            onClick={onCancel}
            disabled={loading}
          >
            {cancelLabel}
          </Button>
        </div>
      )}
    </div>
  );
}
