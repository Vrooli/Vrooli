import { useEffect, useId, useMemo, useRef, useState } from 'react';
import { Copy, MoreHorizontal, Search, WrapText } from 'lucide-react';
import { Button } from '@vrooli/react-component-library/Button/2';
import { writeClipboardText } from '@vrooli/react-component-library/CopyIconButton/1';
import { IconButton } from '@vrooli/react-component-library/IconButton/3';
import { Input } from '@vrooli/react-component-library/Input/1';
import { Textarea as RclTextarea } from '@vrooli/react-component-library/Textarea/1';
import { ActionButton } from './ActionButton';
import { CopyByHand } from './CopyByHand';
import { EVIDENCE_TEXT_PART_SIZE, formatJsonEvidence } from './jsonEvidenceText';
import './JsonEvidenceReader.css';
export interface JsonEvidenceReaderProps {
  title: string;
  value: string;
  description?: string;
  onClose: () => void;
}

/** A read-only, full-content JSON workspace usable by any evidence surface. */
export function JsonEvidenceReader({ title, value, description, onClose }: JsonEvidenceReaderProps) {
  const formatted = useMemo(() => formatJsonEvidence(value), [value]);
  const partOffsets = useMemo(() => {
    const offsets = [0];
    if (!value.length) return [0, 0];
    while ((offsets[offsets.length - 1] ?? 0) < value.length) {
      const start = offsets[offsets.length - 1] ?? 0;
      let end = Math.min(start + EVIDENCE_TEXT_PART_SIZE, value.length);
      if (end < value.length && value.charCodeAt(end) >= 0xdc00 && value.charCodeAt(end) <= 0xdfff && value.charCodeAt(end - 1) >= 0xd800 && value.charCodeAt(end - 1) <= 0xdbff) end -= 1;
      offsets.push(end);
    }
    return offsets;
  }, [value]);
  const heading = useRef<HTMLHeadingElement>(null);
  const partText = useRef<HTMLTextAreaElement>(null);
  const searchInput = useRef<HTMLInputElement>(null);
  const [wrap, setWrap] = useState(true);
  const [copyStatus, setCopyStatus] = useState<'' | 'copied' | 'by-hand'>('');
  const [moreOpen, setMoreOpen] = useState(false);
  const moreId = useId();
  const [fontSize, setFontSize] = useState(14);
  const [textMode, setTextMode] = useState(false);
  const [focusSearchWhenTextOpens, setFocusSearchWhenTextOpens] = useState(false);
  const [part, setPart] = useState(0);
  const [search, setSearch] = useState('');
  const [searchFrom, setSearchFrom] = useState(0);
  const [searchStatus, setSearchStatus] = useState('');
  const [matchSelection, setMatchSelection] = useState<{ start: number; end: number } | null>(null);
  const showTextParts = textMode;
  const visiblePart = Math.max(0, Math.min(part, partOffsets.length - 2));
  const moreButton = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    heading.current?.focus();
  }, []);

  const copy = async () => {
    setCopyStatus(await writeClipboardText(value) ? 'copied' : 'by-hand');
  };
  useEffect(() => { setCopyStatus(''); setTextMode(false); setPart(0); setSearch(''); setSearchFrom(0); setSearchStatus(''); setMatchSelection(null); }, [value]);

  useEffect(() => {
    if (!showTextParts || !focusSearchWhenTextOpens) return;
    searchInput.current?.focus();
    setFocusSearchWhenTextOpens(false);
  }, [focusSearchWhenTextOpens, showTextParts]);

  useEffect(() => {
    if (!matchSelection || !showTextParts || !partText.current) return;
    partText.current.focus();
    partText.current.setSelectionRange(matchSelection.start, matchSelection.end);
  }, [matchSelection, showTextParts]);

  const findInText = () => {
    if (!search) { setSearchStatus('Enter text to find.'); return; }
    let index = value.indexOf(search, searchFrom);
    const wrapped = index < 0 && searchFrom > 0;
    if (wrapped) index = value.indexOf(search);
    if (index < 0) { setSearchStatus('No match in this document.'); return; }
    const nextPart = Math.max(0, partOffsets.findIndex((offset, i) => i < partOffsets.length - 1 && index >= offset && index < (partOffsets[i + 1] ?? value.length)));
    setPart(nextPart);
    setSearchFrom(index + Math.max(1, search.length));
    const partStart = partOffsets[nextPart] ?? 0;
    const partEnd = partOffsets[nextPart + 1] ?? value.length;
    setMatchSelection({ start: index - partStart, end: Math.min(index + search.length, partEnd) - partStart });
    setSearchStatus(`Match begins in part ${String(nextPart + 1)}${index + search.length > partEnd ? ' and continues in later parts' : ''}${wrapped ? ' · Search wrapped' : ''}.`);
  };

  return <section className="json-evidence-reader" aria-label={title}>
    <header className="json-evidence-reader__header">
      <ActionButton type="button" onClick={onClose} variant="secondary">← Back</ActionButton>
      <h2 ref={heading} tabIndex={-1}>{title}</h2>
      <span>JSON · Read only</span>
    </header>
    <p className="json-evidence-reader__context">{description}<span className="json-evidence-reader__mobile-status">{description && ' · '}JSON · Read only</span></p>
    <div className="json-evidence-reader__tools" onKeyDown={event => { if (event.key === 'Escape' && moreOpen) { setMoreOpen(false); moreButton.current?.focus(); } }}>
      <ActionButton type="button" onClick={() => { setTextMode(!showTextParts); setMatchSelection(null); setMoreOpen(false); }} variant="secondary">{showTextParts ? 'Return to formatted view' : 'Read original in parts'}</ActionButton>
      {!showTextParts && <>
      <IconButton type="button" className="json-evidence-reader__tool" size="sm" shape="rounded" surface="ghost" aria-label="Search complete document" title="Search complete document" onClick={() => {
        setTextMode(true); setFocusSearchWhenTextOpens(true); setMatchSelection(null);
      }}><Search aria-hidden="true" size={18} /></IconButton>
      <IconButton type="button" size="sm" shape="rounded" surface="ghost" aria-label="Wrap" title="Wrap" selected={wrap} onClick={() => { setWrap(!wrap); }}><WrapText aria-hidden="true" size={18} /></IconButton>
      </>}
      <IconButton type="button" size="sm" shape="rounded" surface="ghost" aria-label="Copy metadata" title="Copy metadata" onClick={() => void copy()}><Copy aria-hidden="true" size={18} /></IconButton>
      {!showTextParts && <>
      <IconButton ref={moreButton} type="button" className="json-evidence-reader__tool" size="sm" shape="rounded" surface="ghost" aria-label="More document tools" title="More document tools" aria-expanded={moreOpen} aria-controls={moreId} onClick={() => { setMoreOpen(!moreOpen); }}><MoreHorizontal aria-hidden="true" size={18} /></IconButton>
      {moreOpen && <div id={moreId} className="json-evidence-reader__more" aria-label="Document tools">
        <div className="json-evidence-reader__size"><span>Text size</span><Button type="button" variant="ghost" size="sm" shape="square" onClick={() => { setFontSize(size => Math.max(10, size - 1)); }} aria-label="Decrease text size">A−</Button><Button type="button" variant="ghost" size="sm" shape="square" onClick={() => { setFontSize(size => Math.min(24, size + 1)); }} aria-label="Increase text size">A+</Button></div>
        <p>Read only · Complete document</p>
      </div>}
      </>}
      <span role="status">{copyStatus === 'copied' ? 'Copied metadata' : ''}</span>
      {copyStatus === 'by-hand' && <CopyByHand text={value} label="Metadata to copy" />}
    </div>
    {showTextParts ? <div className="json-evidence-reader__parts">
      <p>Read the complete original document in parts. Copy metadata copies the entire document.</p>
      <form onSubmit={event => { event.preventDefault(); findInText(); }}>
        <label>Find in complete document <Input ref={searchInput} data-testid="json-evidence-search-input" value={search} onChange={event => { setSearch(event.target.value); setSearchFrom(0); setSearchStatus(''); }} /></label>
        <ActionButton type="submit" variant="secondary">Find next</ActionButton>
      </form>
      <p role="status">{searchStatus}</p>
      <div className="json-evidence-reader__part-controls">
        <ActionButton type="button" disabled={visiblePart === 0} onClick={() => { setPart(visiblePart - 1); }} variant="secondary">Previous part</ActionButton>
        <span>Part {String(visiblePart + 1)} of {String(partOffsets.length - 1)}</span>
        <ActionButton type="button" disabled={visiblePart >= partOffsets.length - 2} onClick={() => { setPart(visiblePart + 1); }} variant="secondary">Next part</ActionButton>
      </div>
      <RclTextarea ref={partText} readOnly aria-label={`Document text, part ${String(visiblePart + 1)} of ${String(partOffsets.length - 1)}`} value={value.slice(partOffsets[visiblePart], partOffsets[visiblePart + 1])} wrap={wrap ? 'soft' : 'off'} style={{ fontSize }} />
    </div> : <div className="json-evidence-reader__document">
      <RclTextarea readOnly aria-label="Formatted JSON evidence" value={formatted} wrap={wrap ? 'soft' : 'off'} style={{ fontSize }} />
    </div>}
  </section>;
}
