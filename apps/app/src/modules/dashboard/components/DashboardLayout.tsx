import React from "react";
import { Link, useNavigate } from "react-router-dom";
import { AvatarMenu, Footer, Navbar, NotificationBell, type LinkRendererProps } from "@lh/ui";
import { getInitials } from "@lh/ui/utils";
import { useAuth } from "@/modules/auth/contexts/auth-context";
import { useNotificationCenter } from "@/modules/notifications/notification-center-context";

const renderRouterLink = ({ href, children, ...props }: LinkRendererProps) => (
  <Link to={href} {...props}>
    {children}
  </Link>
);

export default function DashboardLayout({ children }: { children: React.ReactNode }) {
  const navigate = useNavigate();
  const { household, signOut } = useAuth();
  const { items, unreadCount, hasMore, loadingMore, loadMoreNotifications, markRead, markAllRead, dismissItem } = useNotificationCenter();
  const urgentUnreadCount = items.filter((item) => item.priority === "high" && !item.read).length;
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
          <div className="flex items-center gap-2.5">
            <NotificationBell
              variant="minimal"
              size="default"
              badgeMode={urgentUnreadCount > 0 ? "count" : "dot"}
              unreadCount={unreadCount}
              pageSize={6}
              hasMore={hasMore}
              loadingMore={loadingMore}
              onLoadMore={() => void loadMoreNotifications()}
              classNames={
                urgentUnreadCount === 0
                  ? { badge: "bg-zinc-400 ring-zinc-950" }
                  : undefined
              }
              items={items.map((item) => ({
                id: item.id,
                category: item.category,
                categoryLabel: item.category_label,
                priority: item.priority,
                title: item.title,
                summary: item.summary,
                actionLabel: item.action_label,
                actionHref: item.action_href,
                read: item.read,
                dismissible: item.dismissible,
                createdAt: item.created_at,
              }))}
              renderLink={renderRouterLink}
              onMarkAllRead={() => void markAllRead()}
              onDismissItem={(id) => void dismissItem(id)}
              onItemClick={(item) => {
                void markRead(item.id);
                if (item.actionHref) {
                  if (item.actionHref.startsWith("http")) {
                    window.location.assign(item.actionHref);
                  } else {
                    navigate(item.actionHref);
                  }
                }
              }}
              footerAction={{
                label: "Manage settings & recommendations",
                href: "/account?tab=notifications",
              }}
            />
            <AvatarMenu
              initials={initials}
              size="md"
              renderLink={renderRouterLink}
              items={[
                { label: "Profile", href: "/account" },
                { label: "Sign Out", onClick: handleSignOut, variant: "danger" },
              ]}
            />
          </div>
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
