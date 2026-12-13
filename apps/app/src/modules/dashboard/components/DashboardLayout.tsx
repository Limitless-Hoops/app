import React from "react";
import { Link } from "react-router-dom";
import { AvatarMenu, Footer, Navbar, type LinkRendererProps } from "@lh/ui";
import { getInitials } from "@lh/ui/utils";
import { useAuth } from "@/modules/auth/contexts/auth-context";

const renderRouterLink = ({ href, children, ...props }: LinkRendererProps) => (
  <Link to={href} {...props}>
    {children}
  </Link>
);

export default function DashboardLayout({ children }: { children: React.ReactNode }) {
  const { household, signOut } = useAuth();
  // The household owner is the signed-in user; there is no `users` array on
  // a household (the old code silently fell back to "U" forever).
  const owner = household?.owner;
  const initials = getInitials(owner?.first_name, owner?.last_name);

  const handleSignOut = async () => {
    await signOut();
  };

  return (
    <div className="min-h-screen bg-background text-white flex flex-col overflow-x-hidden">
      <Navbar
        logoHref="/dashboard"
        renderLink={renderRouterLink}
        actions={
          <AvatarMenu
            initials={initials}
            size="md"
            renderLink={renderRouterLink}
            items={[
              { label: "Profile", href: "/account" },
              { label: "Sign Out", onClick: handleSignOut, variant: "danger" },
            ]}
          />
        }
      />

      {/* Main Content */}
      <main className="mx-auto w-full max-w-6xl flex-1 px-4 sm:px-6 py-6 relative">
        <div className="pointer-events-none absolute -top-12 left-1/4 h-72 w-72 rounded-full bg-primary/10 blur-[110px]" />

        <div className="relative z-10 pb-8">{children}</div>
      </main>

      <Footer renderLink={renderRouterLink} />
    </div>
  );
}
