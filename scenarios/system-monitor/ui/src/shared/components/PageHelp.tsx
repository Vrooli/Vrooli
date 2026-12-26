import { Info } from 'lucide-react';
import { Popover, PopoverParts } from '@vrooli/react-component-library/Popover/1';
import { IconButton } from '@vrooli/react-component-library/IconButton/3';
import type { PageHelpContent } from './pageMeta';
import './PageHelp.css';

interface PageHelpProps {
  title: string;
  content: PageHelpContent;
}

/** Context help beside the page title: one question and its worked meanings. */
export function PageHelp({ title, content }: PageHelpProps) {
  const label = `About ${title}`;
  return (
    <Popover placement="bottom-start" responsive="auto">
      <PopoverParts.Trigger asChild>
        <IconButton
          surface="ghost"
          size="sm"
          className="page-help__trigger"
          aria-label={label}
          title={label}
        >
          <Info size={16} aria-hidden="true" />
        </IconButton>
      </PopoverParts.Trigger>
      <PopoverParts.Content className="page-help" aria-label={label} initialFocus="none">
        <div className="page-help__body">
          <h2>{content.question}</h2>
          <p>{content.description}</p>
          {content.lessons.map(lesson => (
            <div key={lesson.title} className="page-help__lesson">
              <strong>{lesson.title}</strong>
              <p>{lesson.body}</p>
            </div>
          ))}
        </div>
      </PopoverParts.Content>
    </Popover>
  );
}
