import type { ReactNode } from 'react';
import type { LucideIcon } from 'lucide-react';
import { Alert } from '@vrooli/react-component-library/Alert/1';

type CalloutType = 'info' | 'warning' | 'error' | 'success' | 'tip';

interface AdminCalloutProps {
  type: CalloutType;
  title?: string;
  message: ReactNode;
  icon?: LucideIcon;
  actions?: { label: string; onClick: () => void }[];
  className?: string;
}

const toneByType = {
  info: 'info',
  warning: 'warning',
  error: 'danger',
  success: 'success',
  tip: 'info',
} as const;
const titleByType: Record<CalloutType, string> = {
  info: 'Information',
  warning: 'Warning',
  error: 'Error',
  success: 'Success',
  tip: 'Tip',
};

export function AdminCallout({ type, title, message, icon: Icon, actions, className }: AdminCalloutProps) {
  const description = Icon ? (
    <span className="inline-flex items-start gap-2">
      <Icon aria-hidden="true" className="mt-0.5 h-4 w-4 shrink-0" />
      <span>{message}</span>
    </span>
  ) : message;

  return (
    <Alert
      tone={toneByType[type]}
      title={title ?? titleByType[type]}
      description={description}
      actions={actions?.map(({ label, onClick }) => (
        <button key={label} type="button" onClick={onClick} className="rounded-md px-3 py-1.5 text-xs font-medium hover:bg-current/10">
          {label}
        </button>
      ))}
      className={className}
    />
  );
}
