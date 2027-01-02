import { ExternalLink } from 'lucide-react';

export function AwsS3SetupHelp() {
  return (
    <div className="space-y-6 text-sm">
      <section>
        <h3 className="text-base font-semibold text-app-foreground mb-2">Step 1: Create an S3 Bucket</h3>
        <ol className="space-y-3 text-app-muted-foreground">
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">1</span>
            <div>
              <p>Sign in to the <ExternalLinkInline href="https://console.aws.amazon.com/s3/">AWS S3 Console</ExternalLinkInline></p>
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
              <p>Enter a <strong className="text-app-foreground">bucket name</strong></p>
              <p className="text-xs text-app-muted-foreground mt-1">
                Must be globally unique across all AWS accounts. Use lowercase letters, numbers, and hyphens only.
                Example: <code className="text-app-primary bg-app-primary/10 px-1 rounded">mycompany-downloads</code>
              </p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">4</span>
            <div>
              <p>Select your preferred <strong className="text-app-foreground">AWS Region</strong></p>
              <p className="text-xs text-app-muted-foreground mt-1">
                Choose a region close to your users for faster downloads. You'll need to remember this for the configuration step.
              </p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">5</span>
            <div>
              <p>Keep <strong className="text-app-foreground">Block all public access</strong> enabled</p>
              <p className="text-xs text-app-muted-foreground mt-1">
                We use presigned URLs for secure downloads, so the bucket should remain private.
              </p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">6</span>
            <div>
              <p>Click <strong className="text-app-foreground">Create bucket</strong></p>
            </div>
          </li>
        </ol>
      </section>

      <section>
        <h3 className="text-base font-semibold text-app-foreground mb-2">Step 2: Configure CORS</h3>
        <p className="text-app-muted-foreground mb-3">
          CORS (Cross-Origin Resource Sharing) allows browsers to download files from your bucket.
        </p>
        <ol className="space-y-3 text-app-muted-foreground">
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">1</span>
            <div>
              <p>Click on your bucket, then go to the <strong className="text-app-foreground">Permissions</strong> tab</p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">2</span>
            <div>
              <p>Scroll to <strong className="text-app-foreground">Cross-origin resource sharing (CORS)</strong> and click Edit</p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">3</span>
            <div>
              <p>Paste this configuration:</p>
              <pre className="mt-2 p-3 rounded-lg bg-app-surface text-app-muted-foreground text-xs overflow-x-auto">
{`[
  {
    "AllowedHeaders": ["*"],
    "AllowedMethods": ["GET", "HEAD"],
    "AllowedOrigins": ["*"],
    "ExposeHeaders": ["ETag", "Content-Length"],
    "MaxAgeSeconds": 3600
  }
]`}
              </pre>
              <p className="text-xs text-app-muted-foreground mt-2">
                For production, replace <code className="text-app-primary bg-app-primary/10 px-1 rounded">"*"</code> in AllowedOrigins with your domain: <code className="text-app-primary bg-app-primary/10 px-1 rounded">["https://yourdomain.com"]</code>
              </p>
            </div>
          </li>
          <li className="flex gap-3">
            <span className="flex-shrink-0 flex h-6 w-6 items-center justify-center rounded-full bg-app-primary/20 text-app-primary text-xs font-medium">4</span>
            <div>
              <p>Click <strong className="text-app-foreground">Save changes</strong></p>
            </div>
          </li>
        </ol>
      </section>

      <section>
        <h3 className="text-base font-semibold text-app-foreground mb-2">Next: Create Credentials</h3>
        <p className="text-app-muted-foreground">
          You'll need to create IAM credentials to authenticate. Continue to the Credentials step and click the help button there for detailed instructions.
        </p>
      </section>

      <section className="border-t border-app-foreground/10 pt-4">
        <h3 className="text-base font-semibold text-app-foreground mb-3">Official Documentation</h3>
        <ul className="space-y-2">
          <li>
            <ExternalLinkInline href="https://docs.aws.amazon.com/AmazonS3/latest/userguide/creating-bucket.html">
              Creating a bucket - AWS S3 User Guide
            </ExternalLinkInline>
          </li>
          <li>
            <ExternalLinkInline href="https://docs.aws.amazon.com/AmazonS3/latest/userguide/enabling-cors-examples.html">
              CORS configuration - AWS S3 User Guide
            </ExternalLinkInline>
          </li>
          <li>
            <ExternalLinkInline href="https://aws.amazon.com/s3/pricing/">
              S3 Pricing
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
