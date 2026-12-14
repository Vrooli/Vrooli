import { Zap, Eye, MousePointer2, Play, Sparkles } from 'lucide-react';
import type { ReactNode } from 'react';
import { Tabs, type TabsItem } from '@vrooli/react-component-library/Tabs/1';
import type { SectionId, SectionGroup } from './types';

/** Section groups with their configurations */
const SECTION_GROUPS: SectionGroup[] = [
  {
    id: 'stream',
    label: 'Stream',
    sections: [
      { id: 'stream', label: 'Quality', icon: <Zap size={16} /> },
    ],
  },
  {
    id: 'replay',
    label: 'Replay Style',
    sections: [
      { id: 'visual', label: 'Visual', icon: <Eye size={16} /> },
      { id: 'cursor', label: 'Cursor', icon: <MousePointer2 size={16} /> },
      { id: 'playback', label: 'Playback', icon: <Play size={16} /> },
      { id: 'branding', label: 'Branding', icon: <Sparkles size={16} /> },
    ],
  },
];

/** Flat list of all sections for the horizontal tabs */
const ALL_SECTIONS = SECTION_GROUPS.flatMap((group) => group.sections);
const isSectionId = (value: string): value is SectionId =>
  ALL_SECTIONS.some(({ id }) => id === value);

interface PreviewSettingsSidebarProps {
  activeSection: SectionId;
  onSectionChange: (section: SectionId) => void;
  renderSection: (section: SectionId) => ReactNode;
}

export function PreviewSettingsSidebar({
  activeSection,
  onSectionChange,
  renderSection,
}: PreviewSettingsSidebarProps) {
  const items: TabsItem[] = ALL_SECTIONS.map((section) => ({
    id: section.id,
    label: section.label,
    icon: section.icon,
  }));

  return (
    <Tabs
      items={items}
      active={activeSection}
      onChange={(section) => {
        if (isSectionId(section)) onSectionChange(section);
      }}
      panels={Object.fromEntries(ALL_SECTIONS.map(({ id }) => [id, (
        <div className="min-h-0 flex-1 overflow-y-auto p-6">{renderSection(id)}</div>
      )]))}
      className="flex min-h-0 flex-1 flex-col"
      ariaLabel="Preview settings sections"
      density="compact"
      testId="preview-settings-tabs"
    />
  );
}
