import DashboardLayout from "@/modules/dashboard/components/DashboardLayout";
import { Button, Card, CardContent } from "@lh/ui";
import { useNavigate } from "react-router-dom";
import { useAuth } from "@/modules/auth/contexts/auth-context";

export default function DashboardPage() {
  const navigate = useNavigate();
  const { household } = useAuth();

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
        </div>
      </div>
    </DashboardLayout>
  );
}
