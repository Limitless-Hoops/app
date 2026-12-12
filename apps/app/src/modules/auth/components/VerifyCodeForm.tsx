import { useState, useEffect } from "react";
import { Button, OtpInput } from "@lh/ui";

interface VerifyCodeFormProps {
  identifier: string;
  onVerify: (code: string) => void;
  onResend?: () => void;
  loading?: boolean;
}

const PhoneIcon = () => (
  <svg xmlns="http://www.w3.org/2000/svg" width="28" height="28" viewBox="0 0 24 24"
    fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <path d="M22 16.92v3a2 2 0 0 1-2.18 2 19.79 19.79 0 0 1-8.63-3.07A19.5 19.5 0 0 1 4.69 12 19.79 19.79 0 0 1 1.62 3.44 2 2 0 0 1 3.6 1.27h3a2 2 0 0 1 2 1.72c.127.96.361 1.903.7 2.81a2 2 0 0 1-.45 2.11L7.91 8.96a16 16 0 0 0 6.13 6.13l.96-.96a2 2 0 0 1 2.11-.45c.907.339 1.85.573 2.81.7A2 2 0 0 1 22 16.92z" />
  </svg>
);

const EmailIcon = () => (
  <svg xmlns="http://www.w3.org/2000/svg" width="28" height="28" viewBox="0 0 24 24"
    fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round">
    <rect width="20" height="16" x="2" y="4" rx="2" />
    <path d="m22 7-8.97 5.7a1.94 1.94 0 0 1-2.06 0L2 7" />
  </svg>
);

export default function VerifyCodeForm({ identifier, onVerify, onResend, loading }: VerifyCodeFormProps) {
  const [code, setCode] = useState("");
  const [cooldown, setCooldown] = useState(60);

  const isPhone = !identifier.includes("@");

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
      <div className="mx-auto mb-6 flex h-16 w-16 items-center justify-center rounded-full bg-white/5 border border-white/10 text-white shadow-inner">
        {isPhone ? <PhoneIcon /> : <EmailIcon />}
      </div>

      <h1 className="mb-2 text-2xl font-extrabold tracking-tight text-white">
        {isPhone ? "Check your phone" : "Check your inbox"}
      </h1>
      <p className="mb-8 text-sm text-white/60 font-medium">
        We sent a 6-digit code to <br />
        <span className="font-bold text-white mt-1 block">{identifier}</span>
      </p>

      <OtpInput
        value={code}
        onChange={setCode}
        disabled={loading}
        className="mb-8"
      />

      <Button
        className="w-full"
        onClick={handleVerify}
        disabled={code.length < 6 || loading}
      >
        {loading ? "Verifying..." : "Verify Code"}
      </Button>

      <div className="mt-8 text-sm font-medium text-white/40">
        Didn't receive it?{" "}
        {cooldown > 0 ? (
          <span className="text-white/40">Resend in {cooldown}s</span>
        ) : (
          <Button
            type="button"
            variant="link"
            size="xs"
            onClick={handleResendClick}
            disabled={!onResend}
            className="text-white/80 hover:text-white underline p-0 h-auto"
          >
            Click to resend
          </Button>
        )}
      </div>
    </div>
  );
}
