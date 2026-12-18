import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link } from "react-router-dom";
import { Plus, Package, Rocket, AlertCircle } from "lucide-react";
import { Card, CardContent, CardDescription, CardHeader, CardTitle } from "@vrooli/react-component-library/Card/1";
import { Button } from "@vrooli/react-component-library/Button/2";
import { Badge } from "@vrooli/react-component-library/Badge/1";
import { listProfiles } from "../../lib/api";
import { GuidedFlow } from "../deployments/GuidedFlow";

export function Dashboard() {
  const [guidedOpen, setGuidedOpen] = useState(false);
  const { data: profiles, isLoading, error } = useQuery({
    queryKey: ["profiles"],
    queryFn: listProfiles,
  });

  return (
    <div className="space-y-8">
      {/* Hero */}
      <div className="rounded-2xl border border-white/10 bg-gradient-to-r from-slate-950 via-slate-900 to-slate-950 p-6">
        <div className="flex flex-col gap-4 md:flex-row md:items-center md:justify-between">
          <div className="space-y-2">
            <p className="text-xs uppercase tracking-wide text-cyan-300">Guided deployment</p>
            <h1 className="text-3xl font-bold">Make any scenario deployable</h1>
            <p className="text-slate-300 max-w-2xl">
              Follow the scenario-to-desktop style 3-step flow: pick a target, fix blockers (swaps + secrets),
              then export or hand off to scenario-to-*. Clear CTAs and empty states keep new users oriented.
            </p>
          </div>
          <div className="flex flex-wrap gap-3">
            <Button className="gap-2" onClick={() => setGuidedOpen(true)} data-testid="start-guided-flow" variant="primary" size="lg" shape="pill">
              <Rocket className="h-4 w-4" />
              Start guided flow
            </Button>
            <Link to="/analyze">
              <Button variant="outline" className="gap-2" size="lg" shape="pill">
                <Package className="h-4 w-4" />
                Open analyzer
              </Button>
            </Link>
            <Link to="/profiles/new">
              <Button variant="ghost" className="gap-2" size="lg" shape="pill">
                <Plus className="h-4 w-4" />
                New profile
              </Button>
            </Link>
          </div>
        </div>
        <div className="mt-4 rounded-xl border border-white/10 bg-white/5 p-4">
          <div className="flex flex-col gap-4 md:flex-row md:items-center">
            {[
              { id: 1, title: "Choose scenario + tier", desc: "Auto-run analysis to surface fitness & blockers." },
              { id: 2, title: "Plan swaps & secrets", desc: "Use profiles to capture decisions and lift scores." },
              { id: 3, title: "Export or send to packagers", desc: "Bundle manifests or hand-off to scenario-to-*." },
            ].map((item, idx, arr) => (
              <div key={item.id} className="flex flex-1 flex-col gap-2 md:flex-row md:items-center md:gap-4">
                <div className="flex items-center gap-3">
                  <div className="flex h-9 w-9 items-center justify-center rounded-full border border-white/15 bg-slate-900 text-sm font-semibold text-slate-200">
                    {item.id}
                  </div>
                  <div className="space-y-1">
                    <p className="text-sm font-semibold">Step {item.id}: {item.title}</p>
                    <p className="text-xs text-slate-400">{item.desc}</p>
                  </div>
                </div>
                {idx < arr.length - 1 && (
                  <div className="hidden md:block h-px flex-1 bg-white/10" />
                )}
              </div>
            ))}
          </div>
        </div>
      </div>

      {/* First-run checklist */}
      <div className="grid gap-4 md:grid-cols-2">
        <Card>
          <CardHeader>
            <CardTitle>First-run checklist</CardTitle>
            <CardDescription>Get oriented in under a minute</CardDescription>
          </CardHeader>
          <CardContent className="space-y-3">
            {[
              { title: "Run analysis", cta: "Open guided flow", action: () => setGuidedOpen(true) },
              { title: "Create profile", cta: "Create profile", link: "/profiles/new" },
              { title: "Review swaps/secrets", cta: "Open Profiles list", link: "/profiles" },
              { title: "Export or deploy", cta: "Go to deployments", link: "/deployments" },
            ].map((item) => (
              <div key={item.title} className="flex items-center justify-between rounded-lg border border-white/10 bg-white/5 p-3">
                <div className="space-y-1">
                  <p className="text-sm font-semibold">{item.title}</p>
                  <p className="text-xs text-slate-400">Guided CTA keeps new users on the happy path.</p>
                </div>
                {item.link ? (
                  <Link to={item.link}>
                    <Button size="sm" variant="outline" shape="pill">{item.cta}</Button>
                  </Link>
                ) : (
                  <Button size="sm" onClick={item.action} variant="primary" shape="pill">{item.cta}</Button>
                )}
              </div>
            ))}
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>Recently used</CardTitle>
            <CardDescription>Profiles and actions</CardDescription>
          </CardHeader>
          <CardContent className="space-y-2">
            <p className="text-sm text-slate-300">
              Jump back into the profiles you were editing or start a fresh deployment path.
            </p>
            <div className="flex flex-wrap gap-2">
              <Link to="/profiles">
                <Button size="sm" variant="secondary" className="gap-2" shape="pill">
                  <Package className="h-4 w-4" />
                  Profiles
                </Button>
              </Link>
              <Link to="/deployments">
                <Button size="sm" variant="outline" className="gap-2" shape="pill">
                  <Rocket className="h-4 w-4" />
                  Deployments
                </Button>
              </Link>
            </div>
          </CardContent>
        </Card>
      </div>

      {/* Stats Grid */}
      <div className="grid gap-4 md:grid-cols-3">
        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-sm font-medium text-slate-400">
              Total Profiles
            </CardTitle>
            <Package className="h-4 w-4 text-slate-400" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold">
              {isLoading ? "..." : profiles?.length || 0}
            </div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-sm font-medium text-slate-400">
              Active Deployments
            </CardTitle>
            <Rocket className="h-4 w-4 text-slate-400" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold">0</div>
          </CardContent>
        </Card>

        <Card>
          <CardHeader className="flex flex-row items-center justify-between space-y-0 pb-2">
            <CardTitle className="text-sm font-medium text-slate-400">
              Failed Deployments
            </CardTitle>
            <AlertCircle className="h-4 w-4 text-slate-400" />
          </CardHeader>
          <CardContent>
            <div className="text-2xl font-bold">0</div>
          </CardContent>
        </Card>
      </div>

      {/* Recent Profiles */}
      <Card>
        <CardHeader>
          <CardTitle>Recent Profiles</CardTitle>
          <CardDescription>
            {profiles?.length ? `${profiles.length} deployment profile${profiles.length !== 1 ? "s" : ""}` : "No deployment profiles yet"}
          </CardDescription>
        </CardHeader>
        <CardContent>
          {error && (
            <div className="rounded-lg border border-red-500/20 bg-red-500/10 p-4 text-red-200">
              <p className="text-sm">Failed to load profiles: {(error as Error).message}</p>
            </div>
          )}

          {isLoading && (
            <div className="flex items-center justify-center py-8">
              <div className="h-6 w-6 animate-spin rounded-full border-2 border-slate-700 border-t-cyan-400" />
            </div>
          )}

          {!isLoading && !error && profiles?.length === 0 && (
            <div className="flex flex-col items-center justify-center py-12 text-center">
              <Package className="h-12 w-12 text-slate-600 mb-4" />
              <p className="text-slate-400 mb-4">No deployment profiles yet</p>
              <Link to="/profiles/new">
                <Button variant="outline" className="gap-2" size="lg" shape="pill">
                  <Plus className="h-4 w-4" />
                  Create Your First Profile
                </Button>
              </Link>
            </div>
          )}

          {!isLoading && !error && profiles && profiles.length > 0 && (
            <div className="space-y-3">
              {profiles.map((profile) => (
                <Link
                  key={profile.id}
                  to={`/profiles/${profile.id}`}
                  className="block rounded-lg border border-white/10 bg-white/5 p-4 transition-colors hover:bg-white/10"
                >
                  <div className="flex items-center justify-between">
                    <div className="flex-1">
                      <h3 className="font-medium">{profile.name}</h3>
                      <p className="text-sm text-slate-400 mt-1">
                        Scenario: {profile.scenario}
                      </p>
                    </div>
                    <div className="flex items-center gap-2">
                      {profile.tiers?.map((tier) => (
                        <Badge key={tier} tone="neutral">
                          Tier {tier}
                        </Badge>
                      ))}
                      <Badge tone="neutral">v{profile.version}</Badge>
                    </div>
                  </div>
                </Link>
              ))}
            </div>
          )}
        </CardContent>
      </Card>

      <GuidedFlow open={guidedOpen} onClose={() => setGuidedOpen(false)} />
    </div>
  );
}
