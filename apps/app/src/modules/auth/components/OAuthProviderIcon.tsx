import { SocialProviderIcon } from "@lh/ui";
import type { OAuthProviderId } from "@/lib/api";

export function OAuthProviderIcon({
  provider,
  className = "h-4 w-4",
}: {
  provider: OAuthProviderId | string;
  className?: string;
}) {
  if (provider === "google" || provider === "facebook" || provider === "apple") {
    return <SocialProviderIcon provider={provider} className={className} />;
  }

  if (provider === "microsoft") {
    return (
      <svg className={className} viewBox="0 0 24 24" aria-hidden="true">
        <path fill="#F25022" d="M1 1h10v10H1z" />
        <path fill="#7FBA00" d="M13 1h10v10H13z" />
        <path fill="#00A4EF" d="M1 13h10v10H1z" />
        <path fill="#FFB900" d="M13 13h10v10H13z" />
      </svg>
    );
  }

  if (provider === "x") {
    return (
      <svg className={className} viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
        <path d="M18.244 2.25h3.308l-7.227 8.26 8.502 11.24H16.17l-5.214-6.817L4.99 21.75H1.68l7.73-8.835L1.254 2.25H8.08l4.713 6.231zm-1.161 17.52h1.833L7.084 4.126H5.117z" />
      </svg>
    );
  }

  return null;
}
