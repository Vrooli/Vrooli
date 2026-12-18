import { ExternalLink, AlertTriangle } from 'lucide-react';

export function MinioSetupHelp() {
  return (
    <div className="space-y-6 text-sm">
      <section>
        <h3 className="text-base font-semibold text-app-foreground mb-2">What is MinIO?</h3>
        <p className="text-app-muted-foreground">
          MinIO is an open-source, self-hosted object storage server that's fully S3-compatible.
          It runs on your own infrastructure, giving you full control over your data.
        </p>
      </section>

      <section>
        <h3 className="text-base font-semibold text-app-foreground mb-2">Step 1: Install MinIO</h3>
        <p className="text-app-muted-foreground mb-3">
          The easiest way to run MinIO is with Docker:
        </p>
        <pre className="p-3 rounded-lg bg-app-surface text-app-muted-foreground text-xs overflow-x-auto">
{`docker run -d \\
  --name minio \\
  -p 9000:9000 \\
  -p 9001:9001 \\
  -v minio-data:/data \\
  -e MINIO_ROOT_USER=minioadmin \\
  -e MINIO_ROOT_PASSWORD=minioadmin \\
  quay.io/minio/minio server /data --console-address ":9001"`}
        </pre>
        <p className="text-xs text-app-muted-foreground mt-2">
          This starts MinIO with the API on port 9000 and the web console on port 9001.
        </p>
      </section>

      <div className="flex items-start gap-3 rounded-lg border border-app-warning/30 bg-app-warning/10 p-4">
        <AlertTriangle className="h-5 w-5 text-app-warning flex-shrink-0 mt-0.5" />
        <div>
          <p className="font-medium text-app-warning">Change the default credentials!</p>
          <p className="text-app-warning/80 text-xs mt-1">
            Replace <code className="bg-app-warning/20 px-1 rounded">minioadmin</code> with strong, unique credentials for production use.
          </p>
        </div>
      </div>

      <section>
        <h3 className="text-base font-semibold text-app-foreground mb-2">Step 2: Access the Console</h3>
        <ol className="space-y-3 text-app-muted-foreground">
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">1</span>
            <div>
              <p>Open <code className="text-app-primary bg-app-primary/10 px-1 rounded">http://localhost:9001</code> in your browser</p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">2</span>
            <div>
              <p>Log in with your root credentials (default: <code className="text-app-primary bg-app-primary/10 px-1 rounded">minioadmin</code> / <code className="text-app-primary bg-app-primary/10 px-1 rounded">minioadmin</code>)</p>
            </div>
          </li>
        </ol>
      </section>

      <section>
        <h3 className="text-base font-semibold text-app-foreground mb-2">Step 3: Create a Bucket</h3>
        <ol className="space-y-3 text-app-muted-foreground">
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">1</span>
            <div>
              <p>In the console, click <strong className="text-app-foreground">Buckets</strong> in the sidebar</p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">2</span>
            <div>
              <p>Click <strong className="text-app-foreground">Create Bucket</strong></p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">3</span>
            <div>
              <p>Enter a bucket name (e.g., <code className="text-app-primary bg-app-primary/10 px-1 rounded">downloads</code>)</p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">4</span>
            <div>
              <p>Click <strong className="text-app-foreground">Create Bucket</strong></p>
            </div>
          </li>
        </ol>
      </section>

      <section>
        <h3 className="text-base font-semibold text-app-foreground mb-2">Step 4: Create Access Keys</h3>
        <p className="text-app-muted-foreground mb-3">
          For production, create a dedicated service account instead of using root credentials:
        </p>
        <ol className="space-y-3 text-app-muted-foreground">
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">1</span>
            <div>
              <p>Click <strong className="text-app-foreground">Access Keys</strong> in the sidebar</p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">2</span>
            <div>
              <p>Click <strong className="text-app-foreground">Create access key</strong></p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">3</span>
            <div>
              <p>Optionally restrict the policy to specific buckets</p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">4</span>
            <div>
              <p>Click <strong className="text-app-foreground">Create</strong> and save both the Access Key and Secret Key</p>
            </div>
          </li>
        </ol>
      </section>

      <section>
        <h3 className="text-base font-semibold text-app-foreground mb-2">Configuration Notes</h3>
        <div className="space-y-3 text-app-muted-foreground">
          <div className="rounded-lg border border-app-foreground/10 bg-app-foreground/5 p-3">
            <p className="font-medium text-app-foreground">Endpoint URL</p>
            <p className="text-xs text-app-muted-foreground mt-1">
              Use your server's URL with port 9000, e.g., <code className="text-app-primary bg-app-primary/10 px-1 rounded">https://minio.example.com:9000</code>
            </p>
          </div>
          <div className="rounded-lg border border-app-foreground/10 bg-app-foreground/5 p-3">
            <p className="font-medium text-app-foreground">Path-Style URLs</p>
            <p className="text-xs text-app-muted-foreground mt-1">
              MinIO typically requires path-style URLs. Enable "Force path-style URLs" in the configuration step.
            </p>
          </div>
          <div className="rounded-lg border border-app-foreground/10 bg-app-foreground/5 p-3">
            <p className="font-medium text-app-foreground">HTTPS</p>
            <p className="text-xs text-app-muted-foreground mt-1">
              For production, configure MinIO with TLS certificates or put it behind a reverse proxy with HTTPS.
            </p>
          </div>
        </div>
      </section>

      <section className="border-t border-app-foreground/10 pt-4">
        <h3 className="text-base font-semibold text-app-foreground mb-3">Official Documentation</h3>
        <ul className="space-y-2">
          <li>
            <ExternalLinkInline href="https://github.com/minio/minio">
              MinIO GitHub Repository
            </ExternalLinkInline>
            <span className="text-app-muted-foreground text-xs ml-2">— Quick start and Docker commands</span>
          </li>
          <li>
            <ExternalLinkInline href="https://github.com/minio/minio/blob/master/docs/docker/README.md">
              Docker Deployment Guide
            </ExternalLinkInline>
          </li>
          <li>
            <ExternalLinkInline href="https://github.com/minio/mc">
              MinIO Client (mc) - CLI tool
            </ExternalLinkInline>
          </li>
        </ul>
        <p className="text-xs text-app-muted-foreground mt-3">
          Note: MinIO is open source (AGPLv3). Enterprise features are available through MinIO AIStor.
        </p>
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
