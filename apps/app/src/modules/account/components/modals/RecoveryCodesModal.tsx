import { useState } from "react";
import { Alert, Button, Dialog } from "@lh/ui";

interface RecoveryCodesModalProps {
  isOpen: boolean;
  onClose: () => void;
  codes: string[];
}

export function RecoveryCodesModal({ isOpen, onClose, codes }: RecoveryCodesModalProps) {
  const [copied, setCopied] = useState(false);
  const [confirmedSaved, setConfirmedSaved] = useState(false);

  const handleCopyAll = async () => {
    try {
      await navigator.clipboard.writeText(codes.join("\n"));
      setCopied(true);
      setTimeout(() => setCopied(false), 2000);
    } catch {
      // Fallback ignored if clipboard blocked
    }
  };

  const handleDownload = () => {
    const content = [
      "LIMITLESS HOOPS — ONE-TIME ACCOUNT RECOVERY CODES",
      "==================================================",
      "Each code works once if you lose access to all sign-in methods.",
      "Store these somewhere safe (password manager or printed copy).",
      "",
      ...codes.map((c, idx) => `${idx + 1}. ${c}`),
      "",
    ].join("\n");

    const blob = new Blob([content], { type: "text/plain;charset=utf-8" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = "limitless-hoops-recovery-codes.txt";
    a.click();
    URL.revokeObjectURL(url);
  };

  const handlePrint = () => {
    window.print();
  };

  const handleClose = () => {
    setCopied(false);
    setConfirmedSaved(false);
    onClose();
  };

  return (
    <Dialog
      isOpen={isOpen}
      onClose={handleClose}
      size="md"
      title="Save Your One-Time Recovery Codes"
      description="These 8 codes will only be shown once. Any previously generated codes have been invalidated."
    >
      <div className="space-y-4">
        <Alert variant="warning">
          Keep these codes private. Anyone with one of these codes and your email or phone can regain access to your
          account.
        </Alert>

        <div className="grid grid-cols-2 gap-2 rounded-xl border border-white/[0.1] bg-black/40 p-3.5 font-mono text-sm text-white">
          {codes.map((code) => (
            <div
              key={code}
              className="rounded-lg border border-white/[0.06] bg-white/[0.03] px-3 py-2 text-center tracking-wider select-all"
            >
              {code}
            </div>
          ))}
        </div>

        <div className="flex flex-wrap gap-2">
          <Button type="button" variant="surface" size="sm" onClick={handleCopyAll}>
            {copied ? "Copied!" : "Copy All"}
          </Button>
          <Button type="button" variant="surface" size="sm" onClick={handleDownload}>
            Download .txt
          </Button>
          <Button type="button" variant="surface" size="sm" onClick={handlePrint}>
            Print
          </Button>
        </div>

        <label className="flex items-start gap-2.5 rounded-lg border border-white/[0.08] bg-white/[0.02] p-3 text-xs text-zinc-300 cursor-pointer">
          <input
            type="checkbox"
            checked={confirmedSaved}
            onChange={(e) => setConfirmedSaved(e.target.checked)}
            className="mt-0.5 accent-(--lh-accent)"
          />
          <span>I have saved or printed these recovery codes in a safe place.</span>
        </label>

        <div className="flex justify-end">
          <Button type="button" size="sm" disabled={!confirmedSaved} onClick={handleClose}>
            Done
          </Button>
        </div>
      </div>
    </Dialog>
  );
}
