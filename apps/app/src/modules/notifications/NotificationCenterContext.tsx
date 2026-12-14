import { useCallback, useEffect, useState } from "react";
import type { ReactNode } from "react";
import {
  dismissNotificationCenterItem,
  fetchNotificationCenter,
  markAllNotificationCenterRead,
  markNotificationCenterRead,
  restoreNotificationCenterItems,
  type NotificationCenterItem,
} from "@/lib/api";
import { useAuth } from "@/modules/auth/contexts/auth-context";
import { NotificationCenterContext } from "./notification-center-context";

export function NotificationCenterProvider({ children }: { children: ReactNode }) {
  const { session, household } = useAuth();
  const [items, setItems] = useState<NotificationCenterItem[]>([]);
  const [unreadCount, setUnreadCount] = useState(0);
  const [accountRecommendationsCount, setAccountRecommendationsCount] = useState(0);
  const [dismissedCount, setDismissedCount] = useState(0);
  const [loading, setLoading] = useState(false);

  const hasToken = Boolean(session?.access_token);

  const refreshNotifications = useCallback(async () => {
    if (!hasToken) {
      setItems([]);
      setUnreadCount(0);
      setAccountRecommendationsCount(0);
      setDismissedCount(0);
      return;
    }
    setLoading(true);
    try {
      const data = await fetchNotificationCenter();
      setItems(data.items);
      setUnreadCount(data.unread_count);
      setAccountRecommendationsCount(data.account_recommendations_count);
      setDismissedCount(data.dismissed_count);
    } finally {
      setLoading(false);
    }
  }, [hasToken]);

  useEffect(() => {
    if (!hasToken) return;
    let active = true;
    fetchNotificationCenter().then((data) => {
      if (!active) return;
      setItems(data.items);
      setUnreadCount(data.unread_count);
      setAccountRecommendationsCount(data.account_recommendations_count);
      setDismissedCount(data.dismissed_count);
    });
    return () => {
      active = false;
    };
  }, [hasToken, household]);

  const markRead = useCallback(async (id: string) => {
    setItems((prev) =>
      prev.map((item) => (item.id === id ? { ...item, read: true } : item)),
    );
    setUnreadCount((prev) => Math.max(0, prev - 1));
    await markNotificationCenterRead(id);
    await refreshNotifications();
  }, [refreshNotifications]);

  const markAllRead = useCallback(async () => {
    setItems((prev) => prev.map((item) => ({ ...item, read: true })));
    setUnreadCount(0);
    await markAllNotificationCenterRead();
    await refreshNotifications();
  }, [refreshNotifications]);

  const dismissItem = useCallback(async (id: string) => {
    const ok = await dismissNotificationCenterItem(id);
    if (ok) {
      await refreshNotifications();
    }
  }, [refreshNotifications]);

  const restoreDismissed = useCallback(async () => {
    await restoreNotificationCenterItems();
    await refreshNotifications();
  }, [refreshNotifications]);

  return (
    <NotificationCenterContext.Provider
      value={{
        items: hasToken ? items : [],
        unreadCount: hasToken ? unreadCount : 0,
        accountRecommendationsCount: hasToken ? accountRecommendationsCount : 0,
        dismissedCount: hasToken ? dismissedCount : 0,
        loading,
        refreshNotifications,
        markRead,
        markAllRead,
        dismissItem,
        restoreDismissed,
      }}
    >
      {children}
    </NotificationCenterContext.Provider>
  );
}
