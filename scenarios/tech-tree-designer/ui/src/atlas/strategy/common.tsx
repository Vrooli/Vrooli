import { ArrowUpRight, type LucideIcon } from 'lucide-react'
import type { ReactNode } from 'react'
import { Modal } from '../shared'

interface DialogProps {
  title: ReactNode
  children: ReactNode
  onClose: () => void
}
export function Dialog({ title, children, onClose }: DialogProps) {
  return <Modal title={title} onClose={onClose} className="econ-dialog">
    {children}
  </Modal>
}

interface ActionProps {
  icon?: LucideIcon
  children: ReactNode
  detail?: ReactNode
  onClick: () => void
}
export function Action({ icon: Icon, children, detail, onClick }: ActionProps) {
  return <button type="button" className="econ-action" onClick={onClick}>
    {Icon && <Icon size={16} />}<span>{children}</span>
    <span>{detail ?? <ArrowUpRight size={14} />}</span>
  </button>
}

export function Readings({ rows }: { rows: [ReactNode, ReactNode][] }) {
  return <dl className="econ-readings">
    {rows.map(([k, v], i) => <div key={i}><dt>{k}</dt><dd>{v}</dd></div>)}
  </dl>
}
