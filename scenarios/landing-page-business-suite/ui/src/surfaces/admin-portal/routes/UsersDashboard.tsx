import { useEffect, useState, useCallback } from 'react';
import { useNavigate } from 'react-router-dom';
import { AdminLayout } from '../components/AdminLayout';
import { PageHeader } from '../components/PageHeader';
import { Button } from '../../../shared/ui/button';
import {
  Users,
  MessageSquare,
  ClipboardList,
  RefreshCw,
  AlertCircle,
  CheckCircle,
} from 'lucide-react';
import { LAYOUT } from '../config/layout.constants';
import { fetchFeedbackList, type FeedbackRequest } from '../../../shared/api/feedback';
import { getWaitlistEmails } from '../../../shared/api/waitlist';
import type { WaitlistEmail } from '../../../shared/api/types';

interface UsersStats {
  feedbackPending: number;
  feedbackTotal: number;
  waitlistCount: number;
}

/**
 * Users Dashboard - Entry point for customer management
 *
 * Provides quick flows, stats, and navigation for:
 * - User accounts management
 * - Feedback triage
 * - Waitlist management
 */
export function UsersDashboard() {
  const navigate = useNavigate();

  const [stats, setStats] = useState<UsersStats | null>(null);
  const [loading, setLoading] = useState(true);

  const loadStats = useCallback(async () => {
    setLoading(true);
    const [feedbackList, waitlistEmails] = await Promise.all([
      fetchFeedbackList().catch(() => [] as FeedbackRequest[]),
      getWaitlistEmails().catch(() => [] as WaitlistEmail[]),
    ]);

    const feedbackPending = feedbackList.filter(
      (f) => f.status === 'pending' || f.status === 'in_progress'
    ).length;

    setStats({
      feedbackPending,
      feedbackTotal: feedbackList.length,
      waitlistCount: waitlistEmails.length,
    });
    setLoading(false);
  }, []);

  useEffect(() => {
    void loadStats();
  }, [loadStats]);

  return (
    <AdminLayout maxWidth="wide">
      <div className={LAYOUT.sectionSpacing}>
        <PageHeader
          title="Users Dashboard"
          icon={Users}
          iconBgClass="bg-app-primary/10"
          iconColorClass="text-app-primary"
          testId="users-dashboard-header"
        />

        {/* Quick Flows */}
        <div className="mb-8" data-testid="users-quick-flows">
          <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground mb-4">
            Quick flows
          </p>
          <div className="grid gap-4 md:grid-cols-3">
            <QuickFlowCard
              title="View accounts"
              description="Manage user accounts, subscriptions, and sessions"
              icon={Users}
              iconBg="bg-app-primary/20"
              iconColor="text-app-primary"
              onClick={() => { navigate('/admin/accounts'); }}
              testId="flow-accounts"
              badge="Soon"
            />
            <QuickFlowCard
              title="Triage feedback"
              description="Review and respond to user feedback"
              icon={MessageSquare}
              iconBg="bg-app-accent/20"
              iconColor="text-app-accent"
              onClick={() => { navigate('/admin/feedback'); }}
              testId="flow-feedback"
              badge={stats?.feedbackPending ? `${String(stats.feedbackPending)} pending` : undefined}
              badgeVariant={stats?.feedbackPending ? 'warning' : undefined}
            />
            <QuickFlowCard
              title="Manage waitlist"
              description="View and export coming soon signups"
              icon={ClipboardList}
              iconBg="bg-app-success/20"
              iconColor="text-app-success"
              onClick={() => { navigate('/admin/waitlist'); }}
              testId="flow-waitlist"
            />
          </div>
        </div>

        {/* Stats Overview */}
        <div
          className="mb-8 rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-6"
          data-testid="users-stats"
        >
          <div className="flex flex-col gap-3 md:flex-row md:items-center md:justify-between mb-6">
            <div>
              <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">
                User activity
              </p>
              <h2 className="text-xl font-semibold text-app-foreground mt-1">
                Feedback and waitlist overview
              </h2>
            </div>
            <Button
              size="sm"
              variant="outline"
              onClick={() => { void loadStats(); }}
              className="gap-2"
              data-testid="users-stats-refresh"
            >
              <RefreshCw className="h-4 w-4" />
              Refresh
            </Button>
          </div>

          {loading ? (
            <div className="grid gap-4 md:grid-cols-3">
              {[0, 1, 2].map((i) => (
                <div key={i} className="h-24 rounded-xl bg-app-foreground/5 animate-pulse" />
              ))}
            </div>
          ) : stats ? (
            <div className="grid gap-4 md:grid-cols-3">
              <StatCard
                label="Pending feedback"
                value={stats.feedbackPending}
                icon={stats.feedbackPending > 0 ? AlertCircle : CheckCircle}
                iconColor={stats.feedbackPending > 0 ? 'text-app-warning' : 'text-app-success'}
                iconBg={stats.feedbackPending > 0 ? 'bg-app-warning/20' : 'bg-app-success/20'}
                description={
                  stats.feedbackPending > 0
                    ? `${String(stats.feedbackPending)} item${stats.feedbackPending !== 1 ? 's' : ''} need${stats.feedbackPending === 1 ? 's' : ''} attention`
                    : 'All feedback addressed'
                }
                onClick={() => { navigate('/admin/feedback'); }}
              />
              <StatCard
                label="Total feedback"
                value={stats.feedbackTotal}
                icon={MessageSquare}
                iconColor="text-app-accent"
                iconBg="bg-app-accent/20"
                description={`${String(stats.feedbackTotal)} submission${stats.feedbackTotal !== 1 ? 's' : ''} received`}
                onClick={() => { navigate('/admin/feedback'); }}
              />
              <StatCard
                label="Waitlist signups"
                value={stats.waitlistCount}
                icon={ClipboardList}
                iconColor="text-app-primary"
                iconBg="bg-app-primary/20"
                description={
                  stats.waitlistCount > 0
                    ? `${String(stats.waitlistCount)} user${stats.waitlistCount !== 1 ? 's' : ''} waiting`
                    : 'No signups yet'
                }
                onClick={() => { navigate('/admin/waitlist'); }}
              />
            </div>
          ) : null}
        </div>

        {/* Feedback Attention Banner */}
        {stats && stats.feedbackPending > 0 && (
          <div
            className="rounded-2xl border border-app-warning/30 bg-app-warning/10 p-6"
            data-testid="users-feedback-attention"
          >
            <div className="flex items-start gap-4">
              <div className="p-3 rounded-xl bg-app-warning/20">
                <MessageSquare className="h-6 w-6 text-app-warning" />
              </div>
              <div className="flex-1">
                <h3 className="text-lg font-semibold text-app-foreground mb-2">
                  Feedback needs attention
                </h3>
                <p className="text-sm text-app-warning/80 mb-4">
                  You have {stats.feedbackPending} pending feedback{' '}
                  {stats.feedbackPending !== 1 ? 'items' : 'item'} waiting for review.
                  Responding promptly helps build trust with your users.
                </p>
                <Button
                  size="sm"
                  onClick={() => { navigate('/admin/feedback'); }}
                  data-testid="users-feedback-triage"
                >
                  Triage feedback
                </Button>
              </div>
            </div>
          </div>
        )}
      </div>
    </AdminLayout>
  );
}

interface QuickFlowCardProps {
  title: string;
  description: string;
  icon: React.ElementType;
  iconBg: string;
  iconColor: string;
  onClick: () => void;
  testId: string;
  badge?: string;
  badgeVariant?: 'warning' | 'default';
}

function QuickFlowCard({
  title,
  description,
  icon: Icon,
  iconBg,
  iconColor,
  onClick,
  testId,
  badge,
  badgeVariant = 'default',
}: QuickFlowCardProps) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="group rounded-xl border border-app-foreground/10 bg-app-foreground/5 p-4 text-left hover:bg-app-foreground/10 transition-all"
      data-testid={testId}
    >
      <div className="flex items-center gap-3 mb-2">
        <div className={`p-2 rounded-lg ${iconBg}`}>
          <Icon className={`h-4 w-4 ${iconColor}`} />
        </div>
        <p className="font-semibold text-app-foreground">{title}</p>
        {badge && (
          <span
            className={`text-[10px] uppercase px-2 py-0.5 rounded-full ${
              badgeVariant === 'warning'
                ? 'bg-app-warning/20 text-app-warning'
                : 'text-app-muted-foreground'
            }`}
          >
            {badge}
          </span>
        )}
      </div>
      <p className="text-sm text-app-muted-foreground">{description}</p>
      <span className="mt-3 inline-flex items-center gap-1 text-xs font-semibold text-app-muted-foreground group-hover:translate-x-1 transition-transform">
        Go →
      </span>
    </button>
  );
}

interface StatCardProps {
  label: string;
  value: number;
  icon: React.ElementType;
  iconColor: string;
  iconBg: string;
  description: string;
  onClick: () => void;
}

function StatCard({
  label,
  value,
  icon: Icon,
  iconColor,
  iconBg,
  description,
  onClick,
}: StatCardProps) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="rounded-xl border border-app-foreground/10 bg-app-surface/40 p-4 text-left hover:bg-app-surface/60 transition-all"
    >
      <div className="flex items-center gap-3 mb-3">
        <div className={`p-2 rounded-lg ${iconBg}`}>
          <Icon className={`h-5 w-5 ${iconColor}`} />
        </div>
        <p className="text-xs uppercase tracking-[0.3em] text-app-muted-foreground">{label}</p>
      </div>
      <p className="text-3xl font-semibold text-app-foreground mb-1">{value}</p>
      <p className="text-xs text-app-muted-foreground">{description}</p>
    </button>
  );
}
