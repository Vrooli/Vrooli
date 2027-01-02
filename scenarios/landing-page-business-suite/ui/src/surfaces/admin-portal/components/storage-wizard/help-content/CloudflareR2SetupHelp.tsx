import { ExternalLink, AlertTriangle } from 'lucide-react';

export function CloudflareR2SetupHelp() {
  return (
    <div className="space-y-6 text-sm">
      <section>
        <h3 className="text-base font-semibold text-app-foreground mb-2">Step 1: Find Your Account ID</h3>
        <p className="text-app-muted-foreground mb-3">
          Your Cloudflare Account ID is needed to construct the R2 endpoint URL.
        </p>
        <ol className="space-y-3 text-app-muted-foreground">
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">1</span>
            <div>
              <p>Sign in to the <ExternalLinkInline href="https://dash.cloudflare.com/">Cloudflare Dashboard</ExternalLinkInline></p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">2</span>
            <div>
              <p>Look at the URL in your browser:</p>
              <code className="block mt-1 text-xs text-app-primary bg-app-primary/10 px-2 py-1 rounded">
                dash.cloudflare.com/<strong className="text-app-foreground">abc123def456</strong>/...
              </code>
              <p className="text-xs text-app-muted-foreground mt-1">
                The string after the first slash is your Account ID.
              </p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">3</span>
            <div>
              <p>Alternatively: Click any domain, go to <strong className="text-app-foreground">Overview</strong>, scroll to the <strong className="text-app-foreground">API</strong> section on the right</p>
            </div>
          </li>
        </ol>
      </section>

      <section>
        <h3 className="text-base font-semibold text-app-foreground mb-2">Step 2: Create an R2 Bucket</h3>
        <ol className="space-y-3 text-app-muted-foreground">
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">1</span>
            <div>
              <p>In the Cloudflare Dashboard, click <strong className="text-app-foreground">R2</strong> in the left sidebar</p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">2</span>
            <div>
              <p>Click <strong className="text-app-foreground">Create bucket</strong></p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">3</span>
            <div>
              <p>Enter a bucket name (e.g., <code className="text-app-primary bg-app-primary/10 px-1 rounded">my-downloads</code>)</p>
              <p className="text-xs text-app-muted-foreground mt-1">
                Bucket names must be lowercase and can contain hyphens.
              </p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">4</span>
            <div>
              <p>Optionally select a location hint (helps with latency, but R2 is global)</p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">5</span>
            <div>
              <p>Click <strong className="text-app-foreground">Create bucket</strong></p>
            </div>
          </li>
        </ol>
      </section>

      <section>
        <h3 className="text-base font-semibold text-app-foreground mb-2">Step 3: Generate API Token</h3>
        <ol className="space-y-3 text-app-muted-foreground">
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">1</span>
            <div>
              <p>In R2, click <strong className="text-app-foreground">Manage R2 API Tokens</strong> (top right)</p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">2</span>
            <div>
              <p>Click <strong className="text-app-foreground">Create API token</strong></p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">3</span>
            <div>
              <p>Name your token (e.g., <code className="text-app-primary bg-app-primary/10 px-1 rounded">Downloads API</code>)</p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">4</span>
            <div>
              <p>Set permissions to <strong className="text-app-foreground">Object Read & Write</strong></p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">5</span>
            <div>
              <p>Under "Specify bucket(s)", select your bucket for better security (or leave blank for all buckets)</p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">6</span>
            <div>
              <p>Click <strong className="text-app-foreground">Create API Token</strong></p>
            </div>
          </li>
        </ol>
      </section>

      <div className="flex items-start gap-3 rounded-lg border border-app-warning/30 bg-app-warning/10 p-4">
        <AlertTriangle className="h-5 w-5 text-app-warning flex-shrink-0 mt-0.5" />
        <div>
          <p className="font-medium text-app-warning">Save your credentials now!</p>
          <p className="text-app-warning/80 text-xs mt-1">
            Copy both the <strong>Access Key ID</strong> and <strong>Secret Access Key</strong>. The secret key is only shown once!
          </p>
        </div>
      </div>

      <section>
        <h3 className="text-base font-semibold text-app-foreground mb-2">Step 4: Configure CORS (Optional)</h3>
        <p className="text-app-muted-foreground mb-3">
          R2 handles CORS automatically for presigned URLs, but you can customize it if needed:
        </p>
        <ol className="space-y-3 text-app-muted-foreground">
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">1</span>
            <div>
              <p>Click on your bucket, then go to <strong className="text-app-foreground">Settings</strong></p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">2</span>
            <div>
              <p>Scroll to <strong className="text-app-foreground">CORS Policy</strong> and click <strong className="text-app-foreground">Add CORS policy</strong></p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">3</span>
            <div>
              <p>Add your domain(s) to the allowed origins</p>
            </div>
          </li>
        </ol>
      </section>

      <section>
        <h3 className="text-base font-semibold text-app-foreground mb-2">Your R2 Endpoint</h3>
        <p className="text-app-muted-foreground mb-2">
          R2 uses this endpoint format (we'll construct it automatically from your Account ID):
        </p>
        <code className="block text-xs text-app-primary bg-app-primary/10 px-3 py-2 rounded">
          https://<span className="text-app-foreground">[account-id]</span>.r2.cloudflarestorage.com
        </code>
      </section>

      <section className="border-t border-app-foreground/10 pt-4">
        <h3 className="text-base font-semibold text-app-foreground mb-3">Official Documentation</h3>
        <ul className="space-y-2">
          <li>
            <ExternalLinkInline href="https://developers.cloudflare.com/r2/get-started/">
              Get started with R2 - Cloudflare Docs
            </ExternalLinkInline>
          </li>
          <li>
            <ExternalLinkInline href="https://developers.cloudflare.com/r2/api/s3/tokens/">
              Generate API tokens - Cloudflare Docs
            </ExternalLinkInline>
          </li>
          <li>
            <ExternalLinkInline href="https://developers.cloudflare.com/r2/buckets/cors/">
              Configure CORS - Cloudflare Docs
            </ExternalLinkInline>
          </li>
          <li>
            <ExternalLinkInline href="https://developers.cloudflare.com/fundamentals/setup/find-account-and-zone-ids/">
              Find your Account ID - Cloudflare Docs
            </ExternalLinkInline>
          </li>
          <li>
            <ExternalLinkInline href="https://developers.cloudflare.com/r2/pricing/">
              R2 Pricing - Cloudflare Docs
            </ExternalLinkInline>
          </li>
        </ul>
      </section>
    </div>
  );
}

function ExternalLinkInline({ href, children }: { href: string; children: React.ReactNode }) {
  return (
    <a
      href={href}
      target="_blank"
      rel="noopener noreferrer"
      className="inline-flex items-center gap-1 text-app-primary hover:text-app-primary"
    >
      {children}
      <ExternalLink className="h-3 w-3" />
    </a>
  );
}
