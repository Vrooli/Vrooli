import { Globe, MessageCircle, Share2 } from 'lucide-react';

export interface SEOPreviewProps {
  title?: string;
  description?: string;
  url?: string;
  ogImage?: string;
  siteName?: string;
  favicon?: string;
  twitterCard?: 'summary' | 'summary_large_image';
}

export function SEOPreview({
  title = 'Page Title',
  description = 'Page description will appear here. Make sure to keep it under 160 characters for optimal display in search results.',
  url = 'https://example.com',
  ogImage,
  siteName,
  favicon,
  twitterCard = 'summary_large_image',
}: SEOPreviewProps) {
  const displayUrl = url.replace(/^https?:\/\//, '').replace(/\/$/, '');
  const truncatedDescription = description.length > 160
    ? description.substring(0, 157) + '...'
    : description;

  return (
    <div className="space-y-6">
      {/* Google Search Preview */}
      <div className="space-y-2">
        <div className="flex items-center gap-2 text-sm text-app-muted-foreground">
          <Globe className="h-4 w-4" />
          Google Search Preview
        </div>
        <div className="rounded-lg border border-app-foreground/10 bg-white p-4">
          <div className="flex items-center gap-2 mb-1">
            {favicon ? (
              <img src={favicon} alt="" className="h-7 w-7 rounded-full" />
            ) : (
              <div className="h-7 w-7 rounded-full bg-app-surface-muted flex items-center justify-center">
                <Globe className="h-4 w-4 text-app-muted-foreground" />
              </div>
            )}
            <div>
              <div className="text-sm text-app-muted-foreground">{siteName || displayUrl}</div>
              <div className="text-xs text-app-muted-foreground">{displayUrl}</div>
            </div>
          </div>
          <h3 className="text-xl text-app-primary hover:underline cursor-pointer mb-1">
            {title}
          </h3>
          <p className="text-sm text-app-muted-foreground line-clamp-2">
            {truncatedDescription}
          </p>
        </div>
      </div>

      {/* Twitter/X Card Preview */}
      <div className="space-y-2">
        <div className="flex items-center gap-2 text-sm text-app-muted-foreground">
          <MessageCircle className="h-4 w-4" />
          Twitter/X Card Preview
        </div>
        <div className="rounded-xl border border-app-border bg-app-surface overflow-hidden max-w-[500px]">
          {twitterCard === 'summary_large_image' && ogImage && (
            <div className="aspect-[1.91/1] bg-app-surface">
              <img
                src={ogImage}
                alt=""
                className="w-full h-full object-cover"
                onError={(e) => {
                  (e.target as HTMLImageElement).style.display = 'none';
                }}
              />
            </div>
          )}
          <div className="p-3 flex gap-3">
            {twitterCard === 'summary' && (
              <div className="flex-shrink-0">
                {ogImage ? (
                  <img
                    src={ogImage}
                    alt=""
                    className="w-32 h-32 object-cover rounded"
                    onError={(e) => {
                      (e.target as HTMLImageElement).src = '';
                    }}
                  />
                ) : (
                  <div className="w-32 h-32 bg-app-surface rounded flex items-center justify-center">
                    <Globe className="h-8 w-8 text-app-muted-foreground" />
                  </div>
                )}
              </div>
            )}
            <div className="flex-1 min-w-0">
              <div className="text-sm text-app-muted-foreground">{displayUrl}</div>
              <h4 className="font-medium text-app-foreground truncate">{title}</h4>
              <p className="text-sm text-app-muted-foreground line-clamp-2">{truncatedDescription}</p>
            </div>
          </div>
        </div>
      </div>

      {/* Facebook/Open Graph Preview */}
      <div className="space-y-2">
        <div className="flex items-center gap-2 text-sm text-app-muted-foreground">
          <Share2 className="h-4 w-4" />
          Facebook Preview
        </div>
        <div className="rounded-lg border border-app-border bg-white overflow-hidden max-w-[500px]">
          {ogImage && (
            <div className="aspect-[1.91/1] bg-app-surface-muted">
              <img
                src={ogImage}
                alt=""
                className="w-full h-full object-cover"
                onError={(e) => {
                  (e.target as HTMLImageElement).style.display = 'none';
                }}
              />
            </div>
          )}
          <div className="p-3 bg-app-surface-muted">
            <div className="text-xs text-app-muted-foreground uppercase tracking-wide">{displayUrl}</div>
            <h4 className="font-semibold text-app-muted-foreground line-clamp-2 mt-1">{title}</h4>
            <p className="text-sm text-app-muted-foreground line-clamp-2 mt-1">{truncatedDescription}</p>
          </div>
        </div>
      </div>
    </div>
  );
}
