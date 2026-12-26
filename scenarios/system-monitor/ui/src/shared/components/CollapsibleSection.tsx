import { useId, useState } from 'react';
import type { ReactNode } from 'react';
import { ChevronDown, ChevronRight } from 'lucide-react';
import { Button } from '@vrooli/react-component-library/Button/2';
import { SearchInput } from '@vrooli/react-component-library/SearchInput/1';
import { CollapsibleRegion } from '@vrooli/react-component-library/CollapsibleRegion/1';
import './CollapsibleSection.css';

interface CollapsibleSectionProps {
  title: string;
  /** Text shown in parentheses next to title */
  count?: string | number;
  /** Whether the section starts expanded */
  defaultExpanded?: boolean;
  /** Optional search input config */
  search?: {
    label: string;
    placeholder: string;
    value: string;
    onChange: (value: string) => void;
  };
  children: ReactNode;
}

export const CollapsibleSection = ({
  title,
  count,
  defaultExpanded = true,
  search,
  children
}: CollapsibleSectionProps) => {
  const [expanded, setExpanded] = useState(defaultExpanded);
  const contentId = useId();

  return (
    <section className="collapsible-section" aria-label={title}>
      <header className="collapsible-section__header">
        <div className="collapsible-section__heading">
          <h3 className="collapsible-section__title">
            <Button
              type="button"
              variant="ghost"
              size="sm"
              shape="square"
              className="collapsible-section__toggle"
              aria-expanded={expanded}
              aria-controls={contentId}
              onClick={() => { setExpanded(value => !value); }}
            >
              {expanded ? <ChevronDown size={18} aria-hidden="true" /> : <ChevronRight size={18} aria-hidden="true" />}
              <span>{title}</span>
            </Button>
          </h3>
          {count != null && <span className="collapsible-section__count">{count}</span>}
        </div>
        {expanded && search && (
          <SearchInput
            label={search.label}
            labelVisibility="hidden"
            appearance="toolbar"
            size="sm"
            shape="rounded"
            placeholder={search.placeholder}
            value={search.value}
            onValueChange={search.onChange}
          />
        )}
      </header>

      <div id={contentId} className="collapsible-section__content">
        <CollapsibleRegion open={expanded}>
          <div className="collapsible-section__body">{children}</div>
        </CollapsibleRegion>
      </div>
    </section>
  );
};
