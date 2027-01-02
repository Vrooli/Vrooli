import { AdminLayout } from '../components/AdminLayout';

export default function FactoryHome() {
  return (
    <AdminLayout maxWidth="wide">
      <div className="space-y-12">
        <header className="space-y-4">
          <p className="inline-flex items-center rounded-full bg-app-success/10 px-3 py-1 text-xs font-semibold text-app-success border border-app-success/30">
            Landing Page Template
          </p>
          <h1 className="text-4xl font-bold">Generate landing-page scenarios, not a landing page.</h1>
          <p className="text-app-muted-foreground max-w-3xl">
            This scenario is the factory. The actual landing experience (public page + admin portal) belongs inside the generated
            landing template, not the factory itself. Use the actions below to work with templates and spin up new landing scenarios.
          </p>
        </header>

        <div className="grid gap-6 md:grid-cols-3">
          <div className="rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-6 space-y-3">
            <div className="text-sm text-app-muted-foreground">Template</div>
            <div className="text-xl font-semibold">saas-landing-page</div>
            <p className="text-sm text-app-muted-foreground">
              Preview now happens inside the generated scenario (to avoid mixing factory and template logic here).
              Generate, start, and view via <code className="px-1 py-0.5 rounded bg-app-surface">vrooli scenario start &lt;name&gt;</code>.
            </p>
          </div>

          <div className="rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-6 space-y-3">
            <div className="text-sm text-app-muted-foreground">Generation</div>
            <div className="text-xl font-semibold">CLI-first flow</div>
            <p className="text-sm text-app-muted-foreground">Use the CLI to generate a new landing scenario and customize it with agents.</p>
            <code className="block rounded-lg bg-app-surface px-3 py-2 text-xs text-app-muted-foreground border border-app-foreground/10">
              template-manager lifecycle generate landing-page-business-suite --id "vrooli-pro" --display-name "Vrooli Pro" --description "Productivity bundle for developers"
            </code>
          </div>

          <div className="rounded-2xl border border-app-warning/30 bg-app-warning/10 p-6 space-y-3">
            <div className="text-sm text-app-warning/80">Important</div>
            <div className="text-xl font-semibold text-app-warning">Admin portal lives in the template</div>
            <p className="text-sm text-app-warning/90">
              Any admin UX, analytics, or A/B testing logic should be part of the landing template, not this factory. Keep this UI
              focused on template selection and scenario creation.
            </p>
          </div>
        </div>

        <div className="rounded-2xl border border-app-foreground/10 bg-app-foreground/5 p-6 space-y-4">
          <h2 className="text-2xl font-semibold">Working steps</h2>
          <ol className="list-decimal list-inside space-y-2 text-app-muted-foreground text-sm">
            <li>Generate a new landing scenario via the CLI using the command above.</li>
            <li>Develop and test inside the generated scenario (not here) — admin portal, variants, metrics, and payments belong there.</li>
            <li>Preview landing/admin in the generated scenario on its own port.</li>
            <li>Return here only to evolve templates or add new template types.</li>
          </ol>
        </div>
      </div>
    </AdminLayout>
  );
}
