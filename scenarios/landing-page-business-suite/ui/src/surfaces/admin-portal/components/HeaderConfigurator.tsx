import { Card, CardContent, CardDescription, CardHeader, CardTitle } from '../../../shared/ui/card';
import { Button } from '../../../shared/ui/button';
import type {
  ContentSection,
  LandingHeaderConfig,
  HeaderCTAMode,
} from '../../../shared/api';
import { useHeaderConfiguration } from '../hooks/useHeaderConfiguration';

interface HeaderConfiguratorProps {
  config: LandingHeaderConfig;
  sections: ContentSection[];
  onChange: React.Dispatch<React.SetStateAction<LandingHeaderConfig>>;
  variantName: string;
}

export function HeaderConfigurator({ config, sections, onChange, variantName }: HeaderConfiguratorProps) {
  const {
    navTarget,
    setNavTarget,
    downloadsSection,
    updateConfig,
    handleAddLink,
    handleNavLabelChange,
    handleMenuChildChange,
    handleAddMenuChild,
    handleRemoveMenuChild,
    handleVisibilityToggle,
    handleRemoveLink,
    handleAddMenu,
    handleMoveLink,
    handleCTAModeChange,
  } = useHeaderConfiguration({ config, sections, onChange });

  return (
    <Card className="bg-app-foreground/5 border-app-foreground/10 mb-6">
      <CardHeader>
        <CardTitle>Header Presentation</CardTitle>
        <CardDescription className="text-app-muted-foreground">Branding, navigation, and CTA controls</CardDescription>
      </CardHeader>
      <CardContent className="space-y-6">
        {/* Branding Section */}
        <div className="space-y-2">
          <h3 className="text-app-muted-foreground font-medium">Branding</h3>
          <div className="grid gap-4 md:grid-cols-2">
            <div>
              <label className="text-sm text-app-muted-foreground mb-1 block">Display mode</label>
              <select
                value={config.branding.mode}
                onChange={(e) =>
                  { updateConfig((draft) => {
                    draft.branding.mode = e.target.value as LandingHeaderConfig['branding']['mode'];
                  }); }
                }
                className="w-full bg-app-surface/50 border border-app-border rounded-lg px-3 py-2 text-app-foreground"
              >
                <option value="logo_and_name">Logo + Name</option>
                <option value="logo">Logo only</option>
                <option value="name">Name only</option>
                <option value="none">Minimal</option>
              </select>
            </div>
            <div>
              <label className="text-sm text-app-muted-foreground mb-1 block">Mobile emphasis</label>
              <select
                value={config.branding.mobile_preference}
                onChange={(e) =>
                  { updateConfig((draft) => {
                    draft.branding.mobile_preference = e.target.value as LandingHeaderConfig['branding']['mobile_preference'];
                  }); }
                }
                className="w-full bg-app-surface/50 border border-app-border rounded-lg px-3 py-2 text-app-foreground"
              >
                <option value="auto">Show both</option>
                <option value="logo">Logo on mobile</option>
                <option value="name">Name on mobile</option>
                <option value="stacked">Stacked</option>
              </select>
            </div>
          </div>
          <div className="grid gap-4 md:grid-cols-2">
            <div>
              <label className="text-sm text-app-muted-foreground mb-1 block">Brand label</label>
              <input
                type="text"
                value={config.branding.label || variantName}
                onChange={(e) =>
                  { updateConfig((draft) => {
                    draft.branding.label = e.target.value;
                  }); }
                }
                className="w-full bg-app-surface/50 border border-app-border rounded-lg px-3 py-2 text-app-foreground"
                placeholder="Header title"
              />
            </div>
            <div>
              <label className="text-sm text-app-muted-foreground mb-1 block">Subtitle</label>
              <input
                type="text"
                value={config.branding.subtitle || ''}
                onChange={(e) =>
                  { updateConfig((draft) => {
                    draft.branding.subtitle = e.target.value;
                  }); }
                }
                className="w-full bg-app-surface/50 border border-app-border rounded-lg px-3 py-2 text-app-foreground"
                placeholder="Optional tagline"
              />
            </div>
          </div>
        </div>

        {/* Navigation Links Section */}
        <div className="space-y-3">
          <div className="flex items-center justify-between">
            <h3 className="text-app-muted-foreground font-medium">Navigation Links</h3>
            <div className="flex gap-2">
              <select
                value={navTarget}
                onChange={(e) => { setNavTarget(e.target.value); }}
                className="bg-app-surface/50 border border-app-border rounded-lg px-3 py-2 text-app-foreground"
              >
                <option value="">Select target</option>
                {sections.map((section) => (
                  <option
                    key={`${section.section_type}-${String(section.id)}`}
                    value={JSON.stringify({
                      type: 'section',
                      id: section.id,
                      section_type: section.section_type,
                      order: section.order,
                    })}
                  >
                    Section · {section.section_type} #{section.order}
                  </option>
                ))}
                <option
                  value={JSON.stringify({ type: 'downloads' })}
                  disabled={!downloadsSection}
                >
                  Downloads anchor
                </option>
              </select>
              <Button variant="secondary" size="sm" onClick={handleAddLink}>
                Add link
              </Button>
              <Button variant="outline" size="sm" onClick={handleAddMenu}>
                Add menu
              </Button>
            </div>
          </div>
          {config.nav.links.length === 0 ? (
            <p className="text-sm text-app-muted-foreground">
              No manual links added. The header will mirror section order automatically.
            </p>
          ) : (
            <div className="space-y-3">
              {config.nav.links.map((link, index) => (
                <div key={link.id} className="rounded-lg border border-app-foreground/5 bg-app-surface/40 p-3 space-y-2">
                  <div className="flex flex-col gap-2 md:flex-row md:items-center md:justify-between">
                    <div className="flex-1">
                      <label className="text-xs text-app-muted-foreground block mb-1">Label</label>
                      <input
                        type="text"
                        value={link.label}
                        onChange={(e) => { handleNavLabelChange(index, e.target.value); }}
                        className="w-full bg-app-surface/60 border border-app-border rounded px-3 py-2 text-app-foreground"
                      />
                    </div>
                    <div className="flex items-center gap-3 text-xs text-app-muted-foreground">
                      <label className="flex items-center gap-1">
                        <input
                          type="checkbox"
                          checked={link.visible_on?.desktop ?? true}
                          onChange={(e) => { handleVisibilityToggle(index, 'desktop', e.target.checked); }}
                        />
                        Desktop
                      </label>
                      <label className="flex items-center gap-1">
                        <input
                          type="checkbox"
                          checked={link.visible_on?.mobile ?? true}
                          onChange={(e) => { handleVisibilityToggle(index, 'mobile', e.target.checked); }}
                        />
                        Mobile
                      </label>
                    </div>
                    <div className="flex items-center gap-2">
                      <Button variant="ghost" size="icon" onClick={() => { handleMoveLink(index, -1); }} disabled={index === 0}>
                        ↑
                      </Button>
                      <Button
                        variant="ghost"
                        size="icon"
                        onClick={() => { handleMoveLink(index, 1); }}
                        disabled={index === config.nav.links.length - 1}
                      >
                        ↓
                      </Button>
                      <Button variant="destructive" size="icon" onClick={() => { handleRemoveLink(index); }}>
                        ×
                      </Button>
                    </div>
                  </div>
                  <p className="text-xs text-app-muted-foreground">
                    {link.type === 'downloads'
                      ? 'Downloads anchor'
                      : link.type === 'menu'
                        ? 'Dropdown menu'
                        : `Link to ${link.section_type || 'custom target'}`}
                  </p>
                  {link.type === 'menu' && (
                    <div className="space-y-2 rounded-md border border-app-foreground/10 bg-app-surface/60 p-3">
                      <div className="flex items-center justify-between text-xs text-app-muted-foreground">
                        <span>Menu items</span>
                        <Button size="sm" variant="secondary" onClick={() => { handleAddMenuChild(index); }}>
                          Add item
                        </Button>
                      </div>
                      {(!link.children || link.children.length === 0) && (
                        <p className="text-xs text-app-muted-foreground">No items yet.</p>
                      )}
                      {link.children?.map((child, childIndex) => (
                        <div key={child.id} className="flex flex-col gap-2 rounded border border-app-foreground/5 bg-app-surface/50 p-2 md:flex-row md:items-center md:gap-3">
                          <div className="flex-1">
                            <label className="text-[11px] text-app-muted-foreground block mb-1">Item label</label>
                            <input
                              type="text"
                              value={child.label}
                              onChange={(e) => { handleMenuChildChange(index, childIndex, 'label', e.target.value); }}
                              className="w-full bg-app-surface/60 border border-app-border rounded px-3 py-1.5 text-app-foreground"
                            />
                          </div>
                          <div className="flex-1">
                            <label className="text-[11px] text-app-muted-foreground block mb-1">URL or anchor</label>
                            <input
                              type="text"
                              value={child.href ?? ''}
                              onChange={(e) => { handleMenuChildChange(index, childIndex, 'href', e.target.value); }}
                              className="w-full bg-app-surface/60 border border-app-border rounded px-3 py-1.5 text-app-foreground"
                            />
                          </div>
                          <Button variant="destructive" size="sm" onClick={() => { handleRemoveMenuChild(index, childIndex); }}>
                            Remove
                          </Button>
                        </div>
                      ))}
                    </div>
                  )}
                </div>
              ))}
            </div>
          )}
        </div>

        {/* CTA Buttons Section */}
        <div className="grid gap-4 md:grid-cols-2">
          <div className="space-y-2">
            <h3 className="text-app-muted-foreground font-medium">Primary CTA</h3>
            <select
              value={config.ctas.primary.mode}
              onChange={(e) => { handleCTAModeChange('primary', { mode: e.target.value as HeaderCTAMode }); }}
              className="w-full bg-app-surface/50 border border-app-border rounded px-3 py-2 text-app-foreground"
            >
              <option value="inherit_hero">Use hero CTA</option>
              <option value="downloads">Downloads anchor</option>
              <option value="custom">Custom link</option>
              <option value="hidden">Hidden</option>
            </select>
            {config.ctas.primary.mode === 'custom' && (
              <div className="space-y-2">
                <input
                  type="text"
                  className="w-full bg-app-surface/50 border border-app-border rounded px-3 py-2 text-app-foreground"
                  placeholder="Button label"
                  value={config.ctas.primary.label ?? ''}
                  onChange={(e) => { handleCTAModeChange('primary', { label: e.target.value }); }}
                />
                <input
                  type="text"
                  className="w-full bg-app-surface/50 border border-app-border rounded px-3 py-2 text-app-foreground"
                  placeholder="https://example.com"
                  value={config.ctas.primary.href ?? ''}
                  onChange={(e) => { handleCTAModeChange('primary', { href: e.target.value }); }}
                />
              </div>
            )}
          </div>
          <div className="space-y-2">
            <h3 className="text-app-muted-foreground font-medium">Secondary CTA</h3>
            <select
              value={config.ctas.secondary.mode}
              onChange={(e) => { handleCTAModeChange('secondary', { mode: e.target.value as HeaderCTAMode }); }}
              className="w-full bg-app-surface/50 border border-app-border rounded px-3 py-2 text-app-foreground"
            >
              <option value="downloads">Downloads anchor</option>
              <option value="inherit_hero">Use hero CTA</option>
              <option value="custom">Custom link</option>
              <option value="hidden">Hidden</option>
            </select>
            {(config.ctas.secondary.mode === 'custom' || config.ctas.secondary.mode === 'downloads') && (
              <div className="space-y-2">
                <input
                  type="text"
                  className="w-full bg-app-surface/50 border border-app-border rounded px-3 py-2 text-app-foreground"
                  placeholder="Button label"
                  value={config.ctas.secondary.label ?? ''}
                  onChange={(e) => { handleCTAModeChange('secondary', { label: e.target.value }); }}
                />
                {config.ctas.secondary.mode === 'custom' && (
                  <input
                    type="text"
                    className="w-full bg-app-surface/50 border border-app-border rounded px-3 py-2 text-app-foreground"
                    placeholder="https://example.com"
                    value={config.ctas.secondary.href ?? ''}
                    onChange={(e) => { handleCTAModeChange('secondary', { href: e.target.value }); }}
                  />
                )}
              </div>
            )}
          </div>
        </div>

        {/* Behavior Section */}
        <div className="space-y-2">
          <h3 className="text-app-muted-foreground font-medium">Behavior</h3>
          <label className="flex items-center gap-2 text-sm text-app-muted-foreground">
            <input
              type="checkbox"
              checked={config.behavior.sticky}
              onChange={(e) =>
                { updateConfig((draft) => {
                  draft.behavior.sticky = e.target.checked;
                  if (!e.target.checked) {
                    draft.behavior.hide_on_scroll = false;
                  }
                }); }
              }
            />
            Sticky header
          </label>
          <label className="flex items-center gap-2 text-sm text-app-muted-foreground">
            <input
              type="checkbox"
              checked={config.behavior.hide_on_scroll}
              disabled={!config.behavior.sticky}
              onChange={(e) =>
                { updateConfig((draft) => {
                  draft.behavior.hide_on_scroll = e.target.checked;
                }); }
              }
            />
            Hide on downward scroll
          </label>
        </div>
      </CardContent>
    </Card>
  );
}
