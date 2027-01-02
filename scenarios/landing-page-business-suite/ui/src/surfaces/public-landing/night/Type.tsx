import { useEffect, useRef, useState, type CSSProperties, type ReactNode } from 'react';
import { prefersCalm, watchVisible } from './browser';
import type { World } from './theme';

const at = (index: number) => ({ '--i': index }) as CSSProperties;

const FACES = ['vrooli', 'aquila', 'vega', 'worlds'] as const;

/** One label, set in every world's face at once. The letters change over when the world does. */
export function Morph({ children: text }: { children: string }) {
  return <><span className="sr">{text}</span><span className="m" aria-hidden="true">{FACES.map(face =>
    <span key={face} className={`f-${face}`}>{[...text].map((letter, index) => <i key={index} style={at(index)}>{letter}</i>)}</span>)}</span></>;
}

/** Splits canonical text at its configured line breaks. The copy itself is never duplicated. */
function lines(text: string, breaks: readonly number[] = []): string[] {
  const edges = [0, ...breaks.filter(offset => offset > 0 && offset < text.length), text.length];
  return edges.slice(1).map((end, index) => text.slice(edges[index], end).trim());
}

/** Text set on its configured lines. */
export function Lines({ text, breaks }: { text: string; breaks?: readonly number[] }) {
  return <>{lines(text, breaks).map((row, index) => <span key={index}>{index > 0 && ' '}{index > 0 && <br />}{row}</span>)}</>;
}

interface HeadingProps {
  as?: 'h1' | 'h2';
  text: string;
  breaks?: readonly number[];
  /** The world whose type the heading arrives in, before it is set in this section's own. */
  from?: World;
  id?: string; className?: string; live?: boolean;
}

/** A heading arrives in the last world's face and is set again, letter by letter, in its own. */
export function SetHeading({ as: Tag = 'h2', text, breaks, from = 'vrooli', id, className = '', live }: HeadingProps) {
  const node = useRef<HTMLHeadingElement>(null);
  const [calm] = useState(prefersCalm);
  const [arrived, setArrived] = useState(false);
  const rows = lines(text, breaks);
  useEffect(() => {
    if (calm || !node.current) return;
    setArrived(false);
    return watchVisible(node.current, ({ visible, above }) => {
      if (visible) setArrived(true);
      else if (!above) setArrived(false); // so it can be seen again on the way down
    }, { rootMargin: '0px 0px -24% 0px', threshold: 0.4 });
  }, [calm, text]);
  const announce = live ? 'polite' as const : undefined;
  if (calm) return <Tag id={id} className={className || undefined} aria-live={announce}><Lines text={text} breaks={breaks} /></Tag>;
  let letter = 0;
  return <Tag ref={node} id={id} className={`${className} ${arrived ? 'arrived' : ''}`.trim() || undefined} aria-label={rows.join(' ')} aria-live={announce}>
    {rows.map((row, rowIndex) => <span key={rowIndex} aria-hidden="true">{rowIndex > 0 && <br />}{row.split(/\s+/).map((word, wordIndex) =>
      <span key={wordIndex}>{wordIndex > 0 && ' '}<span className="set">{[...word].map((character, index) =>
        <i key={index} style={at(letter++)}><b className={`was f-${from}`}>{character}</b><b className="now">{character}</b></i>)}</span></span>)}</span>)}
  </Tag>;
}

/** Something that rises into place once. */
export function Rise({ children, className = '' }: { children: ReactNode; className?: string }) {
  const node = useRef<HTMLDivElement>(null);
  const [up, setUp] = useState(false);
  useEffect(() => node.current ? watchVisible(node.current, ({ visible }) => { if (visible) setUp(true); }, { rootMargin: '0px 0px -10% 0px' }) : undefined, []);
  return <div ref={node} data-rise="" className={`${className} ${up ? 'up' : ''}`.trim() || undefined}>{children}</div>;
}
