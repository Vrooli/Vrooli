import { useEffect, useState } from 'react';
import { Copy } from 'lucide-react';
import { DialogBody, DialogContent, DialogFooter, DialogHeader, DialogRoot, DialogTitle } from '@vrooli/react-component-library/Dialog/1';
import { ActionButton } from '../../../shared/components/ActionButton';
import './SchedulePlanner.css';

interface SchedulePromptDialogProps {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  prompt: string;
}

export function SchedulePromptDialog({ open, onOpenChange, prompt }: SchedulePromptDialogProps) {
  const [status, setStatus] = useState<'idle' | 'copied' | 'manual'>('idle');
  useEffect(() => { setStatus('idle'); }, [open, prompt]);

  async function copy() {
    try {
      await navigator.clipboard.writeText(prompt);
      setStatus('copied');
    } catch {
      setStatus('manual');
    }
  }

  return <DialogRoot open={open} onOpenChange={onOpenChange} fullScreenMobile contentClassName="system-monitor-modal system-monitor-modal--sm">
    <DialogContent>
      <DialogHeader onClose={() => { onOpenChange(false); }}>
        <DialogTitle>Agent prompt</DialogTitle>
      </DialogHeader>
      <DialogBody className="schedule-prompt__body">
        <p className="schedule-prompt__guide">Paste this into a coding agent on this machine. It contains only job settings and commands, not host readings or device names.</p>
        <textarea className="schedule-prompt__text" aria-label="Schedule prompt" readOnly value={prompt}
          style={{ minHeight: '17rem', maxHeight: '42vh' }}
          onFocus={event => { event.currentTarget.select(); }} />
      </DialogBody>
      <DialogFooter className="schedule-prompt__footer">
        <span role="status" className="schedule-prompt__status">
          {status === 'manual' ? 'Select the text above and copy it manually.' : status === 'copied' ? 'Copied' : ''}
        </span>
        <ActionButton variant="primary" icon={<Copy size={16} />} onClick={() => { void copy(); }}>
          Copy prompt
        </ActionButton>
      </DialogFooter>
    </DialogContent>
  </DialogRoot>;
}
