import { BrandLogo, Button, Card, CardContent, Divider, PageShell } from "@lh/ui";
import { Link } from "react-router-dom";

export default function PrivacyPolicyPage() {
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
            Privacy Policy
          </h1>

          <div className="space-y-6 text-sm sm:text-base leading-relaxed">
            <p>
              <strong>Last Updated:</strong> September 2026
            </p>

            <p>
              At Limitless Hoops, we take your privacy seriously. This Privacy Policy explains how we collect, use, disclose, and safeguard your information when you visit our application.
            </p>

            <section>
              <h2 className="text-xl font-bold text-white mb-2">1. Information We Collect</h2>
              <p>
                We may collect personal information that you voluntarily provide to us when you register on the platform, express an interest in obtaining information about us or our products and services, or otherwise contact us. This includes names, phone numbers, and email addresses.
              </p>
            </section>

            <section>
              <h2 className="text-xl font-bold text-white mb-2">2. How We Use Your Information</h2>
              <p>
                We use the information we collect or receive to facilitate account creation and the logon process, to send administrative information to you, and to fulfill and manage your profile and team roster spots.
              </p>
            </section>

            <section>
              <h2 className="text-xl font-bold text-white mb-2">3. Data Security</h2>
              <p>
                We have implemented appropriate technical and organizational security measures designed to protect the security of any personal information we process. However, no electronic transmission over the internet or information storage technology can be guaranteed to be 100% secure.
              </p>
            </section>

            <section>
              <h2 className="text-xl font-bold text-white mb-2">4. Your Privacy Rights</h2>
              <p>
                Depending on your location, you may have certain rights regarding your personal information, such as the right to request access to or deletion of your data. You may review, change, or terminate your account at any time.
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
