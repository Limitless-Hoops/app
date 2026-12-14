import DashboardLayout from "@/modules/dashboard/components/DashboardLayout";
import { Badge, Button, Card, CardContent } from "@lh/ui";
import { useNavigate } from "react-router-dom";
import { useAuth } from "@/modules/auth/contexts/auth-context";
import { useNotificationCenter } from "@/modules/notifications/notification-center-context";

export default function DashboardPage() {
  const navigate = useNavigate();
  const { household } = useAuth();
  const { accountRecommendationsCount } = useNotificationCenter();

  const userName = household?.owner?.first_name || "User";

  return (
    <DashboardLayout>
      <div className="flex flex-col gap-6 lh-enter-up">
        <div className="flex flex-col gap-1">
          <h1 className="text-xl sm:text-2xl font-display font-bold tracking-tight text-white">
            Welcome, {userName}
          </h1>
          <p className="text-sm text-zinc-400">Manage your household and subscription.</p>
        </div>

        <div className="grid gap-4 md:grid-cols-2 lg:grid-cols-3">
          <Card variant="interactive" className="flex flex-col justify-between">
            <CardContent className="flex flex-1 flex-col justify-between gap-5 p-5">
              <div>
                <h2 className="text-base font-semibold text-zinc-50 mb-1.5">
                  Household &amp; Account
                </h2>
                <p className="text-xs sm:text-sm text-zinc-400 leading-relaxed">
                  View your current subscription plan, manage household members, and update your personal information.
                </p>
              </div>

              <Button
                variant="outline"
                fullWidth
                onClick={() => navigate("/account")}
              >
                Manage account
              </Button>
            </CardContent>
          </Card>

          {accountRecommendationsCount > 0 && (
            <Card variant="highlight" className="flex flex-col justify-between">
              <CardContent className="flex flex-1 flex-col justify-between gap-5 p-5">
                <div>
                  <div className="flex items-center justify-between gap-2 mb-1.5">
                    <h2 className="text-base font-semibold text-zinc-50">
                      Account Recommendations
                    </h2>
                    <Badge variant="warning" size="xs">
                      {accountRecommendationsCount} pending
                    </Badge>
                  </div>
                  <p className="text-xs sm:text-sm text-zinc-400 leading-relaxed">
                    A few quick checkup items can strengthen your recovery protection and keep your household ready.
                  </p>
                </div>

                <Button
                  variant="primary"
                  fullWidth
                  onClick={() => navigate("/account?focus=recommendations")}
                >
                  Review recommendations
                </Button>
              </CardContent>
            </Card>
          )}
        </div>
      </div>
    </DashboardLayout>
  );
}
