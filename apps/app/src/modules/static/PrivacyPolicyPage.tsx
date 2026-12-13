import { BrandLogo, Button, Card, CardContent, Divider, PageShell } from "@lh/ui";
import { Link } from "react-router-dom";
import { useAuth } from "@/modules/auth/contexts/auth-context";

export default function PrivacyPolicyPage() {
  const { session } = useAuth();
  const returnTo = session ? "/dashboard" : "/login";
  const returnLabel = session ? "Return to dashboard" : "Return to login";
  return (
    <PageShell maxWidth="4xl" contentClassName="py-6 sm:py-10">
      <Link
        to="/"
        className="mb-6 text-center flex flex-col items-center lh-enter-up hover:opacity-80 transition-opacity"
      >
        <BrandLogo size="md" />
      </Link>

      <Card variant="glass" className="w-full lh-enter-up" style={{ animationDelay: "60ms" }}>
        <CardContent className="p-6 sm:p-8 text-zinc-300 max-w-none">
          <h1 className="text-xl sm:text-2xl font-display font-bold tracking-tight text-white mb-5">
            Privacy Policy
          </h1>

          <div className="space-y-4 text-sm leading-relaxed">
            <p className="text-zinc-400">
              <strong className="text-zinc-200">Last Updated:</strong> September 2026
            </p>

            <p>
              At Limitless Hoops, we take your privacy seriously. This Privacy Policy explains how we collect, use, disclose, and safeguard your information when you visit our application.
            </p>

            <section>
              <h2 className="text-base font-semibold text-white mb-1.5">1. Information We Collect</h2>
              <p className="text-zinc-400">
                We may collect personal information that you voluntarily provide to us when you register on the platform, express an interest in obtaining information about us or our products and services, or otherwise contact us. This includes names, phone numbers, and email addresses.
              </p>
            </section>

            <section>
              <h2 className="text-base font-semibold text-white mb-1.5">2. How We Use Your Information</h2>
              <p className="text-zinc-400">
                We use the information we collect or receive to facilitate account creation and the logon process, to send administrative information to you, and to fulfill and manage your profile and team roster spots.
              </p>
            </section>

            <section>
              <h2 className="text-base font-semibold text-white mb-1.5">3. Data Security</h2>
              <p className="text-zinc-400">
                We have implemented appropriate technical and organizational security measures designed to protect the security of any personal information we process. However, no electronic transmission over the internet or information storage technology can be guaranteed to be 100% secure.
              </p>
            </section>

            <section>
              <h2 className="text-base font-semibold text-white mb-1.5">4. Your Privacy Rights</h2>
              <p className="text-zinc-400">
                Depending on your location, you may have certain rights regarding your personal information, such as the right to request access to or deletion of your data. You may review, change, or terminate your account at any time.
              </p>
            </section>

            <Divider />

            <div className="text-center">
              <Button asChild variant="link" size="xs" className="text-zinc-400 hover:text-white">
                <Link to={returnTo}>{returnLabel}</Link>
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>
    </PageShell>
  );
}
