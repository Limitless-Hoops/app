import { BrandLogo, Button, Card, CardContent, Divider, PageShell } from "@lh/ui";
import { Link } from "react-router-dom";

export default function TermsOfServicePage() {
  return (
    <PageShell maxWidth="4xl" contentClassName="pt-8 pb-12">
      <Link
        to="/"
        className="mb-10 text-center flex flex-col items-center animate-in fade-in slide-in-from-bottom-4 duration-700 hover:opacity-80 transition-opacity"
      >
        <BrandLogo size="lg" />
      </Link>

      <Card variant="glass" className="w-full animate-in fade-in slide-in-from-bottom-6 duration-1000 delay-150 fill-mode-both">
        <CardContent className="p-8 sm:p-12 text-white/80 prose prose-invert max-w-none">
          <h1 className="text-3xl font-extrabold uppercase tracking-tight text-white mb-8">
            Terms of Service
          </h1>

          <div className="space-y-6 text-sm sm:text-base leading-relaxed">
            <p>
              <strong>Last Updated:</strong> September 2026
            </p>

            <section>
              <h2 className="text-xl font-bold text-white mb-2">1. Acceptance of Terms</h2>
              <p>
                By accessing or using the Limitless Hoops platform, you agree to be bound by these Terms of Service. If you do not agree to all the terms and conditions, you may not access or use the service.
              </p>
            </section>

            <section>
              <h2 className="text-xl font-bold text-white mb-2">2. User Accounts</h2>
              <p>
                To use certain features, you must register for an account. You agree to provide accurate, current, and complete information and to keep your account information updated. You are responsible for all activities that occur under your account.
              </p>
            </section>

            <section>
              <h2 className="text-xl font-bold text-white mb-2">3. Acceptable Use</h2>
              <p>
                You agree not to use the platform for any unlawful purpose or in any way that interrupts, damages, or impairs the service. You are solely responsible for your conduct and any data you submit to the platform.
              </p>
            </section>

            <section>
              <h2 className="text-xl font-bold text-white mb-2">4. Modification of Terms</h2>
              <p>
                We reserve the right to modify these terms at any time. We will notify you of any material changes by posting the new terms on the platform. Your continued use of the service after such modifications will constitute acknowledgment and agreement of the modified terms.
              </p>
            </section>

            <Divider />

            <div className="text-center">
              <Button asChild variant="link" size="xs" className="text-white/60 hover:text-white">
                <Link to="/login">Return to Login</Link>
              </Button>
            </div>
          </div>
        </CardContent>
      </Card>
    </PageShell>
  );
}
