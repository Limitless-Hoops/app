import { createContext, useContext } from "react";
import type { NotificationCenterItem } from "@/lib/api";

export interface NotificationCenterContextValue {
  items: NotificationCenterItem[];
  unreadCount: number;
  accountRecommendationsCount: number;
  dismissedCount: number;
  hasMore: boolean;
  loading: boolean;
  loadingMore: boolean;
  refreshNotifications: () => Promise<void>;
  loadMoreNotifications: () => Promise<void>;
  markRead: (id: string) => Promise<void>;
  markAllRead: () => Promise<void>;
  dismissItem: (id: string) => Promise<void>;
  restoreDismissed: () => Promise<void>;
}

export const NotificationCenterContext = createContext<NotificationCenterContextValue>({
  items: [],
  unreadCount: 0,
  accountRecommendationsCount: 0,
  dismissedCount: 0,
  hasMore: false,
  loading: false,
  loadingMore: false,
  refreshNotifications: async () => {},
  loadMoreNotifications: async () => {},
  markRead: async () => {},
  markAllRead: async () => {},
  dismissItem: async () => {},
  restoreDismissed: async () => {},
});

export function useNotificationCenter(): NotificationCenterContextValue {
  return useContext(NotificationCenterContext);
}
