import type { CSSProperties } from 'react';
import { AdminLayout } from '../components/AdminLayout';
import { PageHeader } from '../components/PageHeader';
import { FormSection } from '../components/FormSection';
import { FormField } from '../components/FormField';
import { inputClassName, textareaClassName } from '../components/formFieldClasses';
import { AdminStatusGrid } from '../components/AdminStatusGrid';
import { LabelWithHelp } from '../components/LabelWithHelp';
import { PasswordInput } from '../components/PasswordInput';
import { ClearableInput } from '../components/ClearableInput';
import { AdminCallout } from '../components/AdminCallout';
import { Button } from '../../../shared/ui/button';
import { ImageUploader } from '../../../shared/ui/ImageUploader';
import { SEOPreview } from '../../../shared/ui/SEOPreview';
import { Textarea } from '../../../shared/ui/textarea';
import { ToggleSwitch } from '../../../shared/ui/ToggleSwitch';
import { InlineAlert } from '../../../shared/ui/InlineAlert';
import { Palette, RefreshCw, Globe, Type, Search, X, ExternalLink, MessageCircle, Mail, Clock, Building2, Scale } from 'lucide-react';
import { DEFAULT_PRIVACY_MARKDOWN, DEFAULT_TERMS_MARKDOWN } from '../../public-landing/site/legalTemplates';
import { useBrandingForm } from '../hooks/useBrandingForm';
import { LAYOUT } from '../config/layout.constants';

export function BrandingSettings() {
  const {
    branding,
    form,
    loading,
    saving,
    error,
    successMessage,
    isDirty,
    brandingHealth,
    loadBrandingData,
    handleInput,
    handleFieldChange,
    handleImageChange,
    applyLogoDerivatives,
    applyFaviconDerivatives,
    applyOgDerivatives,
    handleClearField,
    handleSubmit,
    toggleComingSoon,
    previewPublicLanding,
  } = useBrandingForm();

  const renderColorPreview = (color: string) => {
    if (!color) return null;
    const previewStyle = { backgroundColor: color } as CSSProperties;
    return (
      <div
        className="mt-2 h-8 w-16 rounded-lg border border-app-foreground/10"
        style={previewStyle}
        title={color}
      />
    );
  };

  return (
    <AdminLayout maxWidth="default">
      <div className={LAYOUT.pageSpacing}>
        <PageHeader
          title="Configure how your landing page looks and ranks"
          description="Set your site identity, colors, and SEO defaults. These settings apply site-wide and can be overridden per-variant for specific sections."
          icon={Palette}
          iconBgClass="bg-app-accent/10"
          iconColorClass="text-app-accent"
          testId="branding-header"
          actions={
            <>
              <Button variant="outline" size="sm" onClick={previewPublicLanding} className="gap-2" data-testid="branding-preview">
                <ExternalLink className="h-4 w-4" />
                Preview landing
              </Button>
              <Button variant="ghost" size="sm" onClick={() => { void loadBrandingData(); }} className="gap-2" data-testid="branding-refresh">
                <RefreshCw className="h-4 w-4" />
                Refresh
              </Button>
            </>
          }
        />

        {/* Setup Completeness Indicator */}
        {!loading && (
          <AdminStatusGrid
            testId="branding-health"
            columns={4}
            items={[
              {
                label: 'Site identity',
                status: brandingHealth.checks.identity ? 'success' : 'warning',
                description: brandingHealth.checks.identity ? 'Name and logo set' : 'Add site name and logo',
              },
              {
                label: 'Business contact',
                status: brandingHealth.checks.business ? 'success' : 'warning',
                description: brandingHealth.checks.business ? 'Name, email, and address set' : 'Add legal name, email, and address',
              },
              {
                label: 'SEO defaults',
                status: brandingHealth.checks.seo ? 'success' : 'warning',
                description: brandingHealth.checks.seo ? 'Title and description set' : 'Add page title and description',
              },
              {
                label: 'Social preview',
                status: brandingHealth.checks.ogImage ? 'success' : 'warning',
                description: brandingHealth.checks.ogImage ? 'OG image uploaded' : 'Upload social share image',
              },
            ]}
          />
        )}

        {loading ? (
          <div className="text-app-muted-foreground">Loading branding settings...</div>
        ) : (
          <form onSubmit={(event) => { void handleSubmit(event); }} className="space-y-8">
            {/* Site Identity */}
            <FormSection
              title="Site Identity"
              description="Your site name, tagline, and brand imagery"
              icon={Type}
              iconColorClass="text-app-primary"
              testId="branding-identity-section"
            >
              <div className="space-y-6">
                <div className="grid gap-6 md:grid-cols-2">
                  <FormField label="Site Name">
                    <input
                      type="text"
                      value={form.site_name}
                      onChange={handleInput('site_name')}
                      placeholder="My Landing Page"
                      className={inputClassName}
                    />
                  </FormField>
                  <FormField label="Tagline">
                    <ClearableInput
                      value={form.tagline}
                      onChange={handleInput('tagline')}
                      onClear={() => { void handleClearField('tagline'); }}
                      placeholder="Your catchy tagline"
                    />
                  </FormField>
                </div>

                {/* Logo Upload */}
                <div className="grid gap-6 md:grid-cols-2">
                  <FormField label="Logo" helpText="Upload a high-quality logo (any size). We auto-generate multiple sizes and a square icon.">
                    <ImageUploader
                      value={form.logo_url}
                      onChange={handleImageChange('logo_url')}
                      onUploadComplete={applyLogoDerivatives}
                      category="logo"
                      placeholder="Upload your logo"
                      uploadLabel="Upload Logo"
                      previewSize="lg"
                      alt="Site logo"
                    />
                  </FormField>
                  <FormField label="Logo Icon (Square)">
                    <ImageUploader
                      value={form.logo_icon_url}
                      onChange={handleImageChange('logo_icon_url')}
                      onUploadComplete={applyLogoDerivatives}
                      category="logo"
                      placeholder="Upload square icon"
                      uploadLabel="Upload Icon"
                      previewSize="md"
                      alt="Site icon"
                    />
                  </FormField>
                </div>

                {/* Favicon Upload */}
                <div className="grid gap-6 md:grid-cols-2">
                  <FormField label="Favicon" helpText="Recommended: 32x32 or 16x16 pixels">
                    <ImageUploader
                      value={form.favicon_url}
                      onChange={handleImageChange('favicon_url')}
                      onUploadComplete={applyFaviconDerivatives}
                      category="favicon"
                      placeholder="Upload favicon"
                      uploadLabel="Upload Favicon"
                      previewSize="sm"
                      accept="image/png,image/x-icon,image/vnd.microsoft.icon,image/ico"
                      alt="Favicon"
                    />
                  </FormField>
                  <FormField label="Apple Touch Icon" helpText="Upload any size; we generate 180px touch icon plus small favicon sizes automatically.">
                    <ImageUploader
                      value={form.apple_touch_icon_url}
                      onChange={handleImageChange('apple_touch_icon_url')}
                      onUploadComplete={applyFaviconDerivatives}
                      category="favicon"
                      placeholder="Upload touch icon"
                      uploadLabel="Upload Icon"
                      previewSize="md"
                      alt="Apple touch icon"
                    />
                  </FormField>
                </div>
              </div>
            </FormSection>

            {/* Coming Soon Mode */}
            <FormSection
              title="Coming Soon Mode"
              description="Show a coming soon page to visitors while you prepare your landing page"
              icon={Clock}
              iconColorClass="text-app-warning"
              testId="branding-coming-soon-section"
            >
              <div className="space-y-6">
                {/* Toggle Switch */}
                <div className="flex items-center justify-between">
                  <div>
                    <label htmlFor="coming-soon-toggle" className="text-sm font-medium text-app-foreground">
                      Enable Coming Soon Mode
                    </label>
                    <p className="text-xs text-app-muted-foreground mt-1">
                      When enabled, visitors see a "coming soon" page with email signup
                    </p>
                  </div>
                  <ToggleSwitch
                    id="coming-soon-toggle"
                    checked={form.coming_soon_enabled}
                    onToggle={toggleComingSoon}
                  />
                </div>

                {/* Custom Message (only shown when enabled) */}
                {form.coming_soon_enabled && (
                  <>
                    <FormField label="Custom Message (Optional)" helpText="Leave empty to use the default message">
                      <Textarea
                        value={form.coming_soon_message}
                        onChange={handleInput('coming_soon_message')}
                        placeholder="We are working hard to bring you something amazing. Stay tuned!"
                        rows={3}
                        className={textareaClassName}
                      />
                    </FormField>

                    <AdminCallout
                      type="info"
                      title="Admin panel remains accessible"
                      message={
                        <>
                          The admin panel at <code className="bg-app-surface px-1 rounded">/admin</code> will
                          still be accessible for you to manage your site. Only public routes are affected.
                        </>
                      }
                    />
                  </>
                )}
              </div>
            </FormSection>

            {/* Theme Colors */}
            <FormSection
              title="Theme Colors"
              description="Customize primary accent and background colors"
              icon={Palette}
              iconColorClass="text-app-accent"
              testId="branding-theme-section"
            >
              <div className="grid gap-6 md:grid-cols-2">
                <FormField label="Primary Accent Color">
                  <div className="flex gap-2">
                    <input
                      type="text"
                      value={form.theme_primary_color}
                      onChange={handleInput('theme_primary_color')}
                      placeholder="e.g. a six-digit hex color"
                      className={`flex-1 ${inputClassName}`}
                    />
                    <input
                      type="color"
                      value={form.theme_primary_color || '#3B82F6'}
                      onChange={(e) => { handleFieldChange('theme_primary_color', e.target.value); }}
                      className="mt-1 h-10 w-10 cursor-pointer rounded-lg border border-app-foreground/10 bg-app-surface/70"
                    />
                    {form.theme_primary_color && (
                      <button
                        type="button"
                        onClick={() => { void handleClearField('theme_primary_color'); }}
                        className="mt-1 p-2 text-app-muted-foreground hover:text-app-danger"
                        title="Clear color"
                      >
                        <X className="h-4 w-4" />
                      </button>
                    )}
                  </div>
                  {renderColorPreview(form.theme_primary_color)}
                </FormField>
                <FormField label="Background Color">
                  <div className="flex gap-2">
                    <input
                      type="text"
                      value={form.theme_background_color}
                      onChange={handleInput('theme_background_color')}
                      placeholder="e.g. a six-digit hex color"
                      className={`flex-1 ${inputClassName}`}
                    />
                    <input
                      type="color"
                      value={form.theme_background_color || '#07090F'}
                      onChange={(e) => { handleFieldChange('theme_background_color', e.target.value); }}
                      className="mt-1 h-10 w-10 cursor-pointer rounded-lg border border-app-foreground/10 bg-app-surface/70"
                    />
                    {form.theme_background_color && (
                      <button
                        type="button"
                        onClick={() => { void handleClearField('theme_background_color'); }}
                        className="mt-1 p-2 text-app-muted-foreground hover:text-app-danger"
                        title="Clear color"
                      >
                        <X className="h-4 w-4" />
                      </button>
                    )}
                  </div>
                  {renderColorPreview(form.theme_background_color)}
                </FormField>
              </div>
            </FormSection>

            {/* Default SEO */}
            <FormSection
              title="Default SEO"
              description="Default meta tags for search engines and social sharing (can be overridden per-variant)"
              icon={Search}
              iconColorClass="text-app-success"
              testId="branding-seo-section"
            >
              <div className="grid grid-cols-1 lg:grid-cols-2 gap-8">
                {/* Form Fields */}
                <div className="space-y-6">
                  <FormField label="Default Page Title" charCount={{ current: form.default_title.length, max: 60 }}>
                    <input
                      type="text"
                      value={form.default_title}
                      onChange={handleInput('default_title')}
                      placeholder="My Amazing Product - Tagline Here"
                      maxLength={60}
                      className={inputClassName}
                    />
                  </FormField>

                  <FormField label="Default Description" charCount={{ current: form.default_description.length, max: 160 }}>
                    <Textarea
                      value={form.default_description}
                      onChange={handleInput('default_description')}
                      placeholder="A compelling description of your product or service..."
                      rows={3}
                      maxLength={160}
                      className={textareaClassName}
                    />
                  </FormField>

                  <FormField label="Default OG Image (Social Preview)" helpText="We resize to 1200x630 for you so social shares look crisp.">
                    <ImageUploader
                      value={form.default_og_image_url}
                      onChange={handleImageChange('default_og_image_url')}
                      onUploadComplete={applyOgDerivatives}
                      category="og_image"
                      placeholder="Upload social preview image"
                      uploadLabel="Upload OG Image"
                      previewSize="xl"
                      alt="Social preview image"
                    />
                  </FormField>
                </div>

                  {/* Live Preview */}
                  <div className="space-y-4">
                    <div>
                      <h4 className="text-sm font-medium text-app-muted-foreground mb-4">Live Preview</h4>
                      <p className="text-xs text-app-muted-foreground mb-4">
                        See how your site appears in search results and social shares. Updates as you type.
                      </p>
                    </div>
                    <SEOPreview
                      title={form.default_title || form.site_name || 'Page Title'}
                      description={form.default_description || 'Your page description will appear here...'}
                      url={form.canonical_base_url || 'https://example.com'}
                      ogImage={form.default_og_image_url || undefined}
                      siteName={form.site_name || undefined}
                      favicon={form.favicon_url || undefined}
                      twitterCard="summary_large_image"
                    />
                </div>
              </div>
            </FormSection>

            {/* Technical Settings */}
            <FormSection
              title="Technical Settings"
              description="Canonical URLs, verification codes, and robots.txt"
              icon={Globe}
              iconColorClass="text-app-info"
              testId="branding-technical-section"
            >
              <div className="space-y-6">
                <div className="grid gap-6 md:grid-cols-2">
                  <FormField label="Canonical Base URL" helpText="Used for canonical URLs and sitemap generation">
                    <input
                      type="url"
                      value={form.canonical_base_url}
                      onChange={handleInput('canonical_base_url')}
                      placeholder="https://example.com"
                      className={inputClassName}
                    />
                  </FormField>
                  <FormField label="Google Site Verification">
                    <input
                      type="text"
                      value={form.google_site_verification}
                      onChange={handleInput('google_site_verification')}
                      placeholder="verification-code"
                      className={inputClassName}
                    />
                  </FormField>
                </div>

                <FormField label="robots.txt Content">
                  <Textarea
                    value={form.robots_txt}
                    onChange={handleInput('robots_txt')}
                    placeholder={'User-agent: *\nAllow: /'}
                    rows={5}
                    className={`${textareaClassName} font-mono`}
                  />
                </FormField>
              </div>
            </FormSection>

            {/* Business & Contact */}
            <FormSection
              title="Business & Contact"
              description="Who visitors are dealing with. Shown in the site footer, the contact page, and the privacy policy and terms."
              icon={Building2}
              iconColorClass="text-app-success"
              testId="branding-business-section"
            >
              <div className="space-y-6">
                <div className="grid gap-6 md:grid-cols-2">
                  <FormField label="Legal business name" helpText="Your registered company or trading name, e.g. Example Studio LLC. Falls back to the site name.">
                    <ClearableInput
                      value={form.legal_name}
                      onChange={handleInput('legal_name')}
                      onClear={() => { void handleClearField('legal_name'); }}
                      placeholder="Example Studio LLC"
                      testId="branding-legal-name"
                    />
                  </FormField>
                  <FormField label="Contact email" helpText="Shown publicly on the contact page, footer, and legal pages. Contact form messages are also sent here.">
                    <ClearableInput
                      type="email"
                      value={form.support_email}
                      onChange={handleInput('support_email')}
                      onClear={() => { void handleClearField('support_email'); }}
                      placeholder="hello@yourcompany.com"
                      testId="branding-contact-email"
                    />
                  </FormField>
                </div>
                <FormField label="Mailing address" helpText="One line per address line. Privacy laws and email marketing rules expect a real postal address; a registered agent or PO box is fine.">
                  <div className="space-y-2">
                    <Textarea
                      value={form.contact_address}
                      onChange={handleInput('contact_address')}
                      placeholder={'100 Main Street, Suite 4\nSpringfield, ST 00000\nUnited States'}
                      rows={3}
                      className={textareaClassName}
                      data-testid="branding-contact-address"
                    />
                    {form.contact_address && (
                      <Button type="button" variant="ghost" size="sm" className="gap-1 text-app-muted-foreground" onClick={() => { void handleClearField('contact_address'); }}>
                        <X className="h-3.5 w-3.5" />
                        Remove address
                      </Button>
                    )}
                  </div>
                </FormField>
              </div>
            </FormSection>

            {/* Support Settings */}
            <FormSection
              title="Support"
              description="Configure how visitors can get help (async-first, no sales calls)"
              icon={MessageCircle}
              iconColorClass="text-app-warning"
              testId="branding-support-section"
            >
              <div className="space-y-6">
                <FormField
                  label="AI Chat Agent URL"
                  helpText="Link to your AI assistant (ChatGPT GPT, Claude, or custom chat). Shown in the FAQ section as 'Ask our AI assistant'. Leave empty to hide the support CTA."
                >
                  <ClearableInput
                    type="url"
                    value={form.support_chat_url}
                    onChange={handleInput('support_chat_url')}
                    onClear={() => { void handleClearField('support_chat_url'); }}
                    placeholder="https://chat.openai.com/g/g-your-gpt-id"
                  />
                </FormField>


                {/* SMTP Configuration - only show when a contact email is set */}
                {form.support_email && (
                  <div className="rounded-xl border border-app-foreground/10 bg-app-surface/50 p-4 space-y-4">
                    <div className="flex items-center gap-2">
                      <Mail className="h-4 w-4 text-app-muted-foreground" />
                      <span className="text-sm font-medium text-app-foreground">Email Server Settings</span>
                    </div>
                    <p className="text-xs text-app-muted-foreground">
                      Configure SMTP to send email notifications when feedback is submitted.
                    </p>

                    <div className="grid gap-4 md:grid-cols-2">
                      <div>
                        <LabelWithHelp
                          label="SMTP Host"
                          help="Your email provider's SMTP server address. Common examples: smtp.gmail.com (Gmail), smtp.office365.com (Outlook), email-smtp.us-east-1.amazonaws.com (AWS SES)"
                        />
                        <input
                          type="text"
                          value={form.smtp_host}
                          onChange={handleInput('smtp_host')}
                          placeholder="smtp.gmail.com"
                          className={inputClassName}
                        />
                      </div>
                      <div>
                        <LabelWithHelp
                          label="SMTP Port"
                          help="The port your SMTP server uses. 587 (TLS) is most common and recommended. Some providers use 465 (SSL) or 25 (unencrypted, not recommended)."
                        />
                        <input
                          type="number"
                          value={form.smtp_port}
                          onChange={handleInput('smtp_port')}
                          placeholder="587"
                          className={inputClassName}
                        />
                      </div>
                    </div>

                    <div className="grid gap-4 md:grid-cols-2">
                      <div>
                        <LabelWithHelp
                          label="SMTP Username"
                          help="Usually your full email address (e.g., you@gmail.com). For AWS SES, this is your IAM access key ID."
                        />
                        <input
                          type="text"
                          value={form.smtp_username}
                          onChange={handleInput('smtp_username')}
                          placeholder="you@gmail.com"
                          className={inputClassName}
                        />
                      </div>
                      <div>
                        <LabelWithHelp
                          label="SMTP Password / App Password"
                          help={`For Gmail: You must use an "App Password" (not your regular password). Go to Google Account → Security → 2-Step Verification → App passwords → Generate a new one for "Mail". For Outlook: Use your regular password or an app password if 2FA is enabled.`}
                        />
                        <PasswordInput
                          value={form.smtp_password}
                          onChange={handleInput('smtp_password')}
                          placeholder="Your app password"
                        />
                      </div>
                    </div>

                    <div>
                      <LabelWithHelp
                        label="From Address (optional)"
                        help="The email address that appears in the 'From' field. It must be an explicitly configured, provider-verified sender address; it never falls back to the SMTP username."
                      />
                      <input
                        type="email"
                        value={form.smtp_from}
                        onChange={handleInput('smtp_from')}
                        placeholder="noreply@yourcompany.com (optional)"
                        className={inputClassName}
                      />
                    </div>

                    {/* Gmail Quick Setup Guide */}
                    <details className="group">
                      <summary className="cursor-pointer text-xs text-app-primary hover:text-app-primary">
                        Quick setup guide for Gmail
                      </summary>
                      <div className="mt-2 rounded-lg bg-app-surface/50 p-3 text-xs text-app-muted-foreground space-y-2">
                        <p><strong>1.</strong> Enable 2-Step Verification on your Google Account (required for app passwords)</p>
                        <p><strong>2.</strong> Go to <a href="https://myaccount.google.com/apppasswords" target="_blank" rel="noopener noreferrer" className="text-app-primary hover:underline">myaccount.google.com/apppasswords</a></p>
                        <p><strong>3.</strong> Select "Mail" and your device, then click "Generate"</p>
                        <p><strong>4.</strong> Copy the 16-character password (ignore spaces)</p>
                        <p><strong>5.</strong> Use these settings:</p>
                        <ul className="ml-4 list-disc">
                          <li>Host: <code className="bg-app-surface px-1 rounded">smtp.gmail.com</code></li>
                          <li>Port: <code className="bg-app-surface px-1 rounded">587</code></li>
                          <li>Username: <code className="bg-app-surface px-1 rounded">your-email@gmail.com</code></li>
                          <li>Password: <code className="bg-app-surface px-1 rounded">your-16-char-app-password</code></li>
                        </ul>
                      </div>
                    </details>
                  </div>
                )}
              </div>
            </FormSection>

            {/* Legal Pages */}
            <FormSection
              title="Legal Pages"
              description="Your privacy policy and terms and conditions. Both start from a solid default that fills in your business details automatically — edit freely."
              icon={Scale}
              iconColorClass="text-app-accent"
              testId="branding-legal-section"
            >
              <div className="space-y-8">
                <AdminCallout type="tip" title="Placeholders" message={
                  <span>
                    Use <code className="rounded bg-app-surface px-1">{'{{business_name}}'}</code>, <code className="rounded bg-app-surface px-1">{'{{contact_email}}'}</code>, <code className="rounded bg-app-surface px-1">{'{{contact_address}}'}</code> and <code className="rounded bg-app-surface px-1">{'{{website}}'}</code> to keep a document in step with the details above. The default text is a starting point, not legal advice.
                  </span>
                } />
                {([
                  { kind: 'privacy', label: 'Privacy policy', path: '/privacy', body: 'privacy_policy_markdown', date: 'privacy_effective_date', defaultText: DEFAULT_PRIVACY_MARKDOWN },
                  { kind: 'terms', label: 'Terms and conditions', path: '/terms', body: 'terms_markdown', date: 'terms_effective_date', defaultText: DEFAULT_TERMS_MARKDOWN },
                ] as const).map((doc) => {
                  const usingDefault = !branding?.[doc.body];
                  return (
                    <div key={doc.kind} className="space-y-4 rounded-xl border border-app-foreground/10 bg-app-surface/40 p-4" data-testid={`branding-legal-${doc.kind}`}>
                      <div className="flex flex-wrap items-center justify-between gap-3">
                        <div className="flex items-center gap-2">
                          <span className="text-sm font-medium text-app-foreground">{doc.label}</span>
                          <span className={`rounded-full px-2 py-0.5 text-xs ${usingDefault ? 'bg-app-surface text-app-muted-foreground' : 'bg-app-accent/15 text-app-accent'}`}>
                            {usingDefault ? 'Default template' : 'Customized'}
                          </span>
                        </div>
                        <div className="flex items-center gap-2">
                          <Button type="button" variant="ghost" size="sm" className="gap-1" onClick={() => { window.open(doc.path, '_blank', 'noopener,noreferrer'); }}>
                            <ExternalLink className="h-3.5 w-3.5" />
                            View page
                          </Button>
                          {!usingDefault && (
                            <Button type="button" variant="ghost" size="sm" className="gap-1 text-app-muted-foreground" onClick={() => { void handleClearField(doc.body); }}>
                              <RefreshCw className="h-3.5 w-3.5" />
                              Reset to default
                            </Button>
                          )}
                        </div>
                      </div>
                      <div className="grid gap-4 md:grid-cols-[220px_1fr]">
                        <FormField label="Effective date" helpText="Update this whenever you change the document.">
                          <input
                            type="date"
                            value={form[doc.date]}
                            onChange={handleInput(doc.date)}
                            className={inputClassName}
                            data-testid={`branding-${doc.kind}-date`}
                          />
                        </FormField>
                        <FormField label="Document (Markdown)" helpText="## Heading, - list item, **bold**, [link](https://…). Line breaks inside a paragraph are kept.">
                          <Textarea
                            value={form[doc.body]}
                            onChange={handleInput(doc.body)}
                            rows={14}
                            className={`${textareaClassName} font-mono text-xs leading-relaxed`}
                            data-testid={`branding-${doc.kind}-markdown`}
                          />
                        </FormField>
                      </div>
                      {form[doc.body].trim() === doc.defaultText.trim() && !usingDefault && (
                        <p className="text-xs text-app-muted-foreground">This matches the default template. Use “Reset to default” to keep receiving template improvements.</p>
                      )}
                    </div>
                  );
                })}
              </div>
            </FormSection>

            {/* Save Button */}
            <div className="flex flex-wrap items-center gap-4">
              <Button type="submit" disabled={!isDirty || saving} className="gap-2">
                {saving && <RefreshCw className="h-4 w-4 animate-spin" />}
                {isDirty ? 'Save Changes' : 'No Changes'}
              </Button>
              {branding?.updated_at && (
                <p className="text-xs text-app-muted-foreground">
                  Last updated: {new Date(branding.updated_at).toLocaleString()}
                </p>
              )}
            </div>
            {error && (
              <InlineAlert
                severity="error"
                message={error}
                dismissible={false}
                className="mt-4"
                data-testid="branding-error"
              />
            )}
            {successMessage && (
              <InlineAlert
                severity="success"
                message={successMessage}
                dismissible={false}
                className="mt-4"
                data-testid="branding-success"
              />
            )}
          </form>
        )}
      </div>
    </AdminLayout>
  );
}
