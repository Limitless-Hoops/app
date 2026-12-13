import { BrandLogo, Button, Card, CardContent, Divider, PageShell } from "@lh/ui";
import { Link } from "react-router-dom";
import { useAuth } from "@/modules/auth/contexts/auth-context";

export default function TermsOfServicePage() {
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
            Terms of Service
          </h1>

          <div className="space-y-4 text-sm leading-relaxed">
            <p className="text-zinc-400">
              <strong className="text-zinc-200">Last Updated:</strong> September 2026
            </p>

            <section>
              <h2 className="text-base font-semibold text-white mb-1.5">1. Acceptance of Terms</h2>
              <p className="text-zinc-400">
                By accessing or using the Limitless Hoops platform, you agree to be bound by these Terms of Service. If you do not agree to all the terms and conditions, you may not access or use the service.
              </p>
            </section>

            <section>
              <h2 className="text-base font-semibold text-white mb-1.5">2. User Accounts</h2>
              <p className="text-zinc-400">
                To use certain features, you must register for an account. You agree to provide accurate, current, and complete information and to keep your account information updated. You are responsible for all activities that occur under your account.
              </p>
            </section>

            <section>
              <h2 className="text-base font-semibold text-white mb-1.5">3. Acceptable Use</h2>
              <p className="text-zinc-400">
                You agree not to use the platform for any unlawful purpose or in any way that interrupts, damages, or impairs the service. You are solely responsible for your conduct and any data you submit to the platform.
              </p>
            </section>

            <section>
              <h2 className="text-base font-semibold text-white mb-1.5">4. Modification of Terms</h2>
              <p className="text-zinc-400">
                We reserve the right to modify these terms at any time. We will notify you of any material changes by posting the new terms on the platform. Your continued use of the service after such modifications will constitute acknowledgment and agreement of the modified terms.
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
