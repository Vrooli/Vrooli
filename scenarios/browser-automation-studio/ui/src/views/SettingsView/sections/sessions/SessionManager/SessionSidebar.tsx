import { Settings, Database } from 'lucide-react';
import { SECTION_GROUPS, type SectionId } from './sessionSidebarConfig';

interface SessionSidebarProps {
  activeSection: SectionId;
  onSectionChange: (section: SectionId) => void;
  hasStorageState?: boolean;
  cookieCount?: number;
  localStorageCount?: number;
  serviceWorkerCount?: number;
  historyCount?: number;
  tabsCount?: number;
  hasActiveSession?: boolean;
}

export function SessionSidebar({
  activeSection,
  onSectionChange,
  hasStorageState,
  cookieCount,
  localStorageCount,
  serviceWorkerCount,
  historyCount,
  tabsCount,
  hasActiveSession,
}: SessionSidebarProps) {
  const sectionCounts: Partial<Record<SectionId, number | undefined>> = {
    'cookies': cookieCount,
    'local-storage': localStorageCount,
    'service-workers': serviceWorkerCount,
    'history': historyCount,
    'tabs': tabsCount,
  };

  return (
    <nav className="w-44 flex-shrink-0 border-r border-[color:var(--color-neutral-gray-200)] dark:border-[color:var(--color-neutral-gray-700)] bg-[color:var(--color-neutral-gray-50)] dark:bg-[color:var(--color-neutral-gray-800)]/50 overflow-y-auto">
      {SECTION_GROUPS.map((group) => (
        <div key={group.label} className="py-3">
          <div className="px-4 mb-2 flex items-center gap-2">
            {group.label === 'Settings' ? (
              <Settings size={12} className="text-[color:var(--color-neutral-gray-400)]" />
            ) : (
              <Database size={12} className="text-[color:var(--color-neutral-gray-400)]" />
            )}
            <span className="text-[10px] font-semibold uppercase tracking-wider text-[color:var(--color-neutral-gray-400)] dark:text-[color:var(--color-neutral-gray-500)]">
              {group.label}
            </span>
            {group.label === 'Storage' && hasStorageState && (
              <span className="ml-auto w-2 h-2 rounded-full bg-[color:var(--color-success-green-500)]" title="Storage data available" />
            )}
          </div>
          <ul className="space-y-0.5">
            {group.sections.map((section) => {
              const isActive = activeSection === section.id;
              const count = sectionCounts[section.id];
              const showDot = section.id === 'service-workers' && hasActiveSession;

              return (
                <li key={section.id}>
                  <button
                    onClick={() => onSectionChange(section.id)}
                    className={`w-full px-4 py-2 text-left text-sm flex items-center gap-2 transition-colors ${
                      isActive
                        ? 'bg-[color:var(--color-primary-blue-100)] dark:bg-[color:var(--color-primary-blue-900)]/40 text-[color:var(--color-primary-blue-700)] dark:text-[color:var(--color-primary-blue-300)] font-medium'
                        : 'text-[color:var(--color-neutral-gray-600)] dark:text-[color:var(--color-neutral-gray-400)] hover:bg-[color:var(--color-neutral-gray-100)] dark:hover:bg-[color:var(--color-neutral-gray-800)]'
                    }`}
                  >
                    <span className={isActive ? 'text-app-primary dark:text-[color:var(--color-primary-blue-400)]' : ''}>{section.icon}</span>
                    <span className="flex-1">{section.label}</span>
                    {count !== undefined && count > 0 && (
                      <span
                        className={`text-[10px] px-1.5 py-0.5 rounded-full ${
                          isActive
                            ? 'bg-[color:var(--color-primary-blue-200)] dark:bg-[color:var(--color-primary-blue-800)] text-[color:var(--color-primary-blue-700)] dark:text-[color:var(--color-primary-blue-300)]'
                            : 'bg-[color:var(--color-neutral-gray-200)] dark:bg-[color:var(--color-neutral-gray-700)] text-[color:var(--color-neutral-gray-600)] dark:text-[color:var(--color-neutral-gray-400)]'
                        }`}
                      >
                        {count}
                      </span>
                    )}
                    {showDot && (
                      <span className="w-2 h-2 rounded-full bg-[color:var(--color-success-green-500)]" title="Active session" />
                    )}
                  </button>
                </li>
              );
            })}
          </ul>
        </div>
      ))}
    </nav>
  );
}
