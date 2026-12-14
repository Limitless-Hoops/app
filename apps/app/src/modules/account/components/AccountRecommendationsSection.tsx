import { useState } from "react";
import { Badge, Button, Card, CardContent } from "@lh/ui";
import type { NotificationCenterItem } from "@/lib/api";
import { useNotificationCenter } from "@/modules/notifications/notification-center-context";

export function AccountRecommendationsSection({
  onNavigateToSetting,
}: {
  onNavigateToSetting: (tabId: string, settingId?: string, title?: string) => void;
}) {
  const { items, dismissedCount, dismissItem, markRead, restoreDismissed } = useNotificationCenter();
  const [expanded, setExpanded] = useState(true);

  const recommendations = items.filter(
    (item) => item.category === "account" && item.id.startsWith("rec-"),
  );

  if (recommendations.length === 0 && dismissedCount === 0) {
    return null;
  }

  return (
    <Card
      data-setting-id="recommendations"
      variant={recommendations.length > 0 ? "highlight" : "glass"}
      className="mb-5"
    >
      <CardContent className="p-4 sm:p-5 space-y-3">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-2.5 flex-wrap">
            <h2 className="text-sm sm:text-base font-semibold text-white">
              Account Recommendations
            </h2>
            {recommendations.length > 0 ? (
              <Badge variant="warning" size="xs">
                {recommendations.length} suggested
              </Badge>
            ) : (
              <Badge variant="success" size="xs">
                All reviewed
              </Badge>
            )}
          </div>
          <div className="flex items-center gap-2">
            {dismissedCount > 0 && (
              <Button variant="ghost" size="xs" onClick={() => void restoreDismissed()}>
                Restore dismissed ({dismissedCount})
              </Button>
            )}
            {recommendations.length > 0 && (
              <Button variant="ghost" size="xs" onClick={() => setExpanded((v) => !v)}>
                {expanded ? "Collapse" : "Show"}
              </Button>
            )}
          </div>
        </div>

        <p className="text-xs text-zinc-400">
          Personalized steps to protect your household access, recovery readiness, and player safety contacts.
        </p>

        {expanded && recommendations.length > 0 && (
          <div className="space-y-2.5 pt-1">
            {recommendations.map((rec: NotificationCenterItem) => (
              <div
                key={rec.id}
                className="rounded-xl border border-white/[0.08] bg-black/30 p-3.5 flex flex-col sm:flex-row sm:items-center justify-between gap-3"
              >
                <div className="min-w-0 space-y-1">
                  <div className="flex items-center gap-2 flex-wrap">
                    <span className="text-xs sm:text-sm font-semibold text-zinc-100">
                      {rec.title}
                    </span>
                    <Badge
                      variant={rec.priority === "high" ? "destructive" : "outline"}
                      size="xs"
                    >
                      {rec.priority === "high" ? "Important" : "Recommended"}
                    </Badge>
                  </div>
                  <p className="text-xs text-zinc-400 leading-relaxed">
                    <strong className="text-zinc-300 font-medium">Why: </strong>
                    {rec.why}
                  </p>
                </div>

                <div className="flex items-center gap-2 shrink-0">
                  {rec.dismissible && (
                    <Button
                      variant="ghost"
                      size="xs"
                      onClick={() => void dismissItem(rec.id)}
                    >
                      Dismiss
                    </Button>
                  )}
                  <Button
                    size="xs"
                    variant="outline"
                    onClick={() => {
                      void markRead(rec.id);
                      if (rec.tab_id) {
                        onNavigateToSetting(rec.tab_id, rec.setting_id, rec.title);
                      }
                    }}
                  >
                    {rec.action_label} →
                  </Button>
                </div>
              </div>
            ))}
          </div>
        )}
      </CardContent>
    </Card>
  );
}
