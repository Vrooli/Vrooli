import { AdminLayout } from '../components/AdminLayout';
import { PageHeader } from '../components/PageHeader';
import { FormSection } from '../components/FormSection';
import { LAYOUT } from '../config/layout.constants';
import { Card, CardContent } from '../../../shared/ui/card';
import { Button } from '../../../shared/ui/button';
import { Activity, Users, Server, Calendar, RefreshCw, TrendingUp, ChevronLeft, ChevronRight } from 'lucide-react';
import { formatCredits } from '../../../shared/api';
import { formatDateTime } from '../../../shared/lib/dateFormatters';
import { useUsageDashboard } from '../hooks/useUsageDashboard';
import { Progress } from '@vrooli/react-component-library/Progress/1';
import '../presentation/admin-progress.css';

export function UsageDashboard() {
  const {
    summary,
    totalUsage,
    sortedAppTotals,
    topUsers,
    recentRecords,
    formattedPeriod,
    isCurrentPeriod,
    loading,
    fetchSummary,
    navigateMonth,
  } = useUsageDashboard();

  return (
    <AdminLayout maxWidth="wide">
      <div className={LAYOUT.pageSpacing}>
        <PageHeader
          title="Usage Dashboard"
          description="Monitor AI credit usage across all users"
          icon={Activity}
          iconBgClass="bg-app-warning/10"
          iconColorClass="text-app-warning"
          testId="usage-header"
          actions={
            <Button onClick={() => { void fetchSummary(); }} disabled={loading} className="gap-2" variant="outline">
              <RefreshCw className={`h-4 w-4 ${loading ? 'animate-spin' : ''}`} />
              Refresh
            </Button>
          }
        />

        {/* Period Selector */}
        <Card className={LAYOUT.card.base}>
          <CardContent className="py-4">
            <div className="flex items-center justify-center gap-4">
              <Button variant="ghost" size="sm" aria-label="Previous month" onClick={() => { navigateMonth(-1); }}>
                <ChevronLeft className="h-4 w-4" />
              </Button>
              <div className="flex items-center gap-2">
                <Calendar className="h-5 w-5 text-app-muted-foreground" />
                <span className="text-lg font-medium">{formattedPeriod}</span>
              </div>
              <Button
                variant="ghost"
                size="sm"
                aria-label="Next month"
                onClick={() => { navigateMonth(1); }}
                disabled={isCurrentPeriod}
              >
                <ChevronRight className="h-4 w-4" />
              </Button>
            </div>
          </CardContent>
        </Card>

        {loading ? (
          <div className="text-center py-8 text-app-muted-foreground">Loading usage data...</div>
        ) : !summary ? (
          <Card className={`${LAYOUT.card.base} border-dashed`}>
            <CardContent className="pt-6 text-center">
              <Activity className="h-12 w-12 text-app-muted-foreground mx-auto mb-4" />
              <p className="text-app-muted-foreground">No usage data available</p>
            </CardContent>
          </Card>
        ) : (
          <>
            {/* Overview Stats */}
            <div className="grid grid-cols-1 md:grid-cols-3 gap-4">
              <Card className={LAYOUT.card.base}>
                <CardContent className="pt-6">
                  <div className="flex items-center gap-4">
                    <div className="p-3 rounded-lg bg-app-primary/20">
                      <Users className="h-6 w-6 text-app-primary" />
                    </div>
                    <div>
                      <p className="text-sm text-app-muted-foreground">Active Users</p>
                      <p className="text-2xl font-bold">{summary.total_users}</p>
                    </div>
                  </div>
                </CardContent>
              </Card>

              <Card className={LAYOUT.card.base}>
                <CardContent className="pt-6">
                  <div className="flex items-center gap-4">
                    <div className="p-3 rounded-lg bg-app-accent/20">
                      <TrendingUp className="h-6 w-6 text-app-accent" />
                    </div>
                    <div>
                      <p className="text-sm text-app-muted-foreground">Total Credits Used</p>
                      <p className="text-2xl font-bold">{formatCredits(totalUsage)}</p>
                    </div>
                  </div>
                </CardContent>
              </Card>

              <Card className={LAYOUT.card.base}>
                <CardContent className="pt-6">
                  <div className="flex items-center gap-4">
                    <div className="p-3 rounded-lg bg-app-success/20">
                      <Activity className="h-6 w-6 text-app-success" />
                    </div>
                    <div>
                      <p className="text-sm text-app-muted-foreground">Total Operations</p>
                      <p className="text-2xl font-bold">{summary.total_records}</p>
                    </div>
                  </div>
                </CardContent>
              </Card>
            </div>

            {/* Usage by App */}
            {sortedAppTotals.length > 0 && (
              <FormSection
                title="Usage by App"
                description="Credit consumption per application"
                icon={Server}
                iconColorClass="text-app-muted-foreground"
              >
                  <div className="space-y-3">
                    {sortedAppTotals.map(({ app, usage, percentage }) => (
                      <div key={app} className="space-y-1">
                        <div className="flex items-center justify-between text-sm">
                          <span className="font-medium">{app}</span>
                          <span className="text-app-muted-foreground">
                            {formatCredits(usage)} ({percentage.toFixed(1)}%)
                          </span>
                        </div>
                        <Progress className="admin-progress" label={`${app} credit usage`} value={percentage} showValue={false} size="md" />
                      </div>
                    ))}
                  </div>
              </FormSection>
            )}

            {/* Top Users */}
            {topUsers.length > 0 && (
              <FormSection
                title="Top Users"
                description="Highest credit consumers this period"
                icon={Users}
                iconColorClass="text-app-muted-foreground"
              >
                <div className="divide-y divide-app-border">
                  {topUsers.map(({ user, usage }, index) => (
                    <div key={user} className="flex items-center justify-between py-3">
                      <div className="flex items-center gap-3">
                        <span className="text-app-muted-foreground w-6">{index + 1}.</span>
                        <span className="font-medium">{user}</span>
                      </div>
                      <span className="text-app-muted-foreground">{formatCredits(usage)} credits</span>
                    </div>
                  ))}
                </div>
              </FormSection>
            )}

            {/* Recent Records */}
            {recentRecords.length > 0 && (
              <FormSection
                title="Recent Activity"
                description="Latest usage records"
                icon={Activity}
                iconColorClass="text-app-muted-foreground"
              >
                <div className="overflow-x-auto">
                  <table className="w-full text-sm">
                    <thead>
                      <tr className="text-left text-app-muted-foreground border-b border-app-border">
                        <th className="pb-3 pr-4">User</th>
                        <th className="pb-3 pr-4">Type</th>
                        <th className="pb-3 pr-4">App</th>
                        <th className="pb-3 pr-4 text-right">Credits</th>
                        <th className="pb-3 text-right">Last Activity</th>
                      </tr>
                    </thead>
                    <tbody className="divide-y divide-app-border/50">
                      {recentRecords.map((record) => (
                        <tr key={record.id}>
                          <td className="py-3 pr-4">{record.user_identity}</td>
                          <td className="py-3 pr-4">
                            <code className="text-xs bg-app-surface px-2 py-0.5 rounded">
                              {record.limit_key}
                            </code>
                          </td>
                          <td className="py-3 pr-4 text-app-muted-foreground">
                            {record.app_bundle_key || '-'}
                          </td>
                          <td className="py-3 pr-4 text-right">
                            {formatCredits(record.usage_amount)}
                          </td>
                          <td className="py-3 text-right text-app-muted-foreground">
                            {formatDateTime(record.last_operation_at, 'full')}
                          </td>
                        </tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              </FormSection>
            )}
          </>
        )}
      </div>
    </AdminLayout>
  );
}
