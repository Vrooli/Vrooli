import { useLayoutEffect, useRef } from 'react';
import { Textarea } from '@vrooli/react-component-library/Textarea/1';
import './CopyByHand.css';

export const COPY_BY_HAND = 'This browser didn’t copy it. The text is selected: press Ctrl+C or ⌘C, or hold it on a phone.';

/** The text itself, already selected, where a browser lets no button copy. */
export function CopyByHand({ text, label }: { text: string; label: string }) {
  const area = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => {
    area.current?.focus();
    area.current?.select();
  }, [text]);
  return <div className="copy-by-hand">
    <p role="status">{COPY_BY_HAND}</p>
    <Textarea ref={area} aria-label={label} readOnly value={text} rows={4} />
  </div>;
}
