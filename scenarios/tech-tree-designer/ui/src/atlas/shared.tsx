import { strings } from "../consts/strings"
import { i18n } from "../i18n"
import { ArrowLeft, ArrowRight, X } from 'lucide-react'
import { useContext, useEffect, useId, useRef, type ReactNode } from 'react'
import { SaveStatus, useAtlas } from './context'

export function Travel() {
  const {back, forward, canBack, canForward} = useAtlas()
  return <div className="atlas-travel row">
    <button className="icon-btn" type="button" disabled={!canBack} onClick={back} aria-label={i18n.t(strings.atlas.workspace.back)}><ArrowLeft size={16}/></button>
    <button className="icon-btn" type="button" disabled={!canForward} onClick={forward} aria-label={i18n.t(strings.atlas.workspace.forward)}><ArrowRight size={16}/></button>
  </div>
}

interface ModalProps {
  title: ReactNode; subtitle?: ReactNode; onClose: () => void; children: ReactNode; wide?: boolean; className?: string
}
export function Modal({title, subtitle, onClose, children, wide, className = ''}: ModalProps) {
  const ref = useRef<HTMLDialogElement>(null)
  const id = useId()
  const {message,conflict}=useContext(SaveStatus)
  useEffect(() => {
    const dialog = ref.current
    dialog?.showModal()
    return () => dialog?.close()
  }, [])
  return <dialog className={`atlas-modal ${wide ? 'wide' : ''} ${className}`} ref={ref} aria-labelledby={id}
    onCancel={e=>{ e.preventDefault(); onClose() }}>
    <div className="modal-heading row">
      <div className="stack"><h2 id={id}>{title}</h2>{subtitle && <div className="muted">{subtitle}</div>}</div>
      <button className="icon-btn push" type="button" onClick={onClose} aria-label={i18n.t(strings.atlas.workspace.close)}><X size={20}/></button>
    </div>
    {conflict && <ConflictNotice/>}
    <div className="modal-inner">{children}</div>
    {!conflict && <div role="status" className="atlas-toast">{message}</div>}
  </dialog>
}

export function ConflictNotice(){
  const {conflict,reload,keepDraft}=useContext(SaveStatus)
  if(!conflict) return null
  return <div role="alert" className="atlas-notice">
    <span>{conflict}</span>
    <button type="button" className="btn" onClick={keepDraft}>{i18n.t(strings.atlas.workspace.keepDraft)}</button>
    <button type="button" className="btn" onClick={reload}>{i18n.t(strings.atlas.workspace.reloadLatest)}</button>
  </div>
}
