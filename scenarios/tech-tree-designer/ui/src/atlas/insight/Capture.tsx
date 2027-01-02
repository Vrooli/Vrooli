import { strings } from "../../consts/strings"
import { i18n } from "../../i18n"
import { useEffect, useRef, useState, type FormEvent } from 'react'
import { FileText, Mic, MicOff, X } from 'lucide-react'
import { useAtlas } from '../context'
import { uid, type Document } from '../model'
import { Modal } from '../shared'
import { blankBelief, hasText, oneOf, record, sources, type Source, type Thought } from './records'

type Speech = {
  lang: string
  continuous: boolean
  onresult: (event: {resultIndex:number; results:ArrayLike<ArrayLike<{transcript:string}>>}) => void
  onerror: (event: {error:string}) => void
  onend: () => void
  start(): void
  stop(): void
  abort(): void
}
type VoiceWindow = Window & {SpeechRecognition?: new () => Speech; webkitSpeechRecognition?: new () => Speech}

function useDictation(append: (piece:string) => void) {
  const browser: VoiceWindow = window
  const Recognition = browser.SpeechRecognition ?? browser.webkitSpeechRecognition
  const microphone = useRef<Speech>()
  const [listening,setListening] = useState(false)
  const [problem,setProblem] = useState('')
  useEffect(() => () => {
    const previous = microphone.current
    microphone.current = undefined
    previous?.abort()
  },[])
  function toggle() {
    if (microphone.current) { microphone.current.stop(); return }
    if (!Recognition) { setProblem('Browser dictation is unavailable. Use your keyboard microphone or paste a transcript.'); return }
    setProblem('')
    try {
      const mic = new Recognition()
      microphone.current = mic
      mic.lang = navigator.language
      mic.continuous = true
      mic.onresult = event => {
        if (microphone.current !== mic) return
        for (let i=event.resultIndex; i<event.results.length; i++) {
          const transcript = event.results[i]?.[0]?.transcript
          if (transcript) append(transcript)
        }
      }
      mic.onerror = event => {
        if (microphone.current !== mic) return
        setProblem(event.error === 'not-allowed' ? 'Microphone access was denied. Allow it or paste a transcript.' :
          'Dictation stopped. Retry, use keyboard dictation or paste a transcript.')
      }
      mic.onend = () => {
        if (microphone.current === mic) { microphone.current = undefined; setListening(false) }
      }
      mic.start()
      setListening(true)
    } catch {
      microphone.current = undefined
      setListening(false)
      setProblem('Unable to start dictation. Use your keyboard microphone or paste a transcript.')
    }
  }
  return {toggle,listening,problem}
}

export function Capture() {
  const atlas = useAtlas()
  const [body,setBody] = useState('')
  const [reference,setReference] = useState('')
  const [author,setAuthor] = useState('')
  const [source,setSource] = useState<Source>('Text')
  const [problem,setProblem] = useState('')
  const [reading,setReading] = useState(false)
  const [saving,setSaving] = useState(false)
  const file = useRef<HTMLInputElement>(null)
  const editor = useRef<HTMLTextAreaElement>(null)
  const [target,setTarget] = useState(atlas.tiles.find(t => t.id === (atlas.focus || atlas.target) && !t.archived))
  const [system,setSystem] = useState(atlas.view !== 'plan' ? atlas.systems.find(s => s.id === atlas.system) : undefined)
  const voice = useDictation(text => setBody(before => before ? before+' '+text : text))
  useEffect(() => { editor.current?.focus() },[])
  const locked = saving || atlas.busy
  const pending = reading || locked || voice.listening

  async function upload(doc: File) {
    setProblem('')
    setReading(true)
    try {
      if (doc.size > 100*1024) throw new Error('This file exceeds 100 KB. Paste the relevant excerpt and give its source.')
      const text = new TextDecoder('utf-8',{fatal:true}).decode(await doc.arrayBuffer())
      if (!hasText(text) || text.includes('\0') || text.startsWith('%PDF-')) throw new TypeError()
      setBody(before => before ? before+'\n\n'+text : text)
      setSource('Document')
      setReference(doc.name)
    } catch(error) {
      setProblem(error instanceof TypeError ? 'Choose a UTF-8 text file, or paste an excerpt.' :
        error instanceof Error ? error.message : 'This document could not be read.')
    } finally { setReading(false) }
  }
  async function submit(event: FormEvent) {
    event.preventDefault()
    if (pending || !hasText(body)) return
    const thought: Thought = {id:uid(),body,source,by:author.trim(),reference:reference.trim(),at:new Date().toISOString()}
    if (new TextEncoder().encode(JSON.stringify(thought)).byteLength > 120*1024) {
      setProblem('This capture exceeds 120 KB. Split it into shorter excerpts.')
      return
    }
    const changes: Document[] = [record('thought',thought)]
    if (target || system) changes.push(record('belief',{...blankBelief(thought.id,target?.id,system?.id),at:thought.at}))
    setSaving(true)
    try {
      await atlas.commit('Captured a thought', changes)
      // Closing a pending capture must not replace a subsequent draft on acknowledgement.
      if (editor.current?.isConnected) atlas.open('knowledge',thought.id)
    } catch {
      setSaving(false)
      setProblem('The thought was not saved. Your text is still here.')
    }
  }
  return <Modal title={i18n.t(strings.atlas.insight.captureAThought)} subtitle={atlas.world.name} onClose={() => atlas.close()} className="ins-modal">
    <form className="stack ins-form" aria-busy={saving} onSubmit={event => { void submit(event) }}>
      <textarea ref={editor} disabled={locked} className="ins-capture" rows={6} value={body} onChange={e => setBody(e.target.value)}
        onKeyDown={e => { if ((e.ctrlKey || e.metaKey) && e.key === 'Enter') e.currentTarget.form?.requestSubmit() }}
        aria-label={i18n.t(strings.atlas.insight.originalThought)} placeholder={i18n.t(strings.atlas.insight.whatSOnYourMindAQuestionIdea)}/>
      <div className="ins-row">
        <select aria-label={i18n.t(strings.atlas.insight.captureSource)} value={source} disabled={pending}
          onChange={e => {if (oneOf(sources,e.target.value)) setSource(e.target.value)}}>
          {sources.map(s => <option key={s}>{s}</option>)}
        </select>
        <button type="button" className="btn ins-plain" disabled={reading || locked}
          onClick={() => {if (source === 'Voice') voice.toggle(); else setSource('Voice')}}>
          {voice.listening ? <MicOff size={16}/> : <Mic size={16}/>}
          {voice.listening ? 'Stop' : source === 'Voice' ? 'Start dictation' : 'Dictate'}
        </button>
        <input ref={file} hidden disabled={pending} type="file" aria-label={i18n.t(strings.atlas.insight.textFile)} accept=".md,.txt,.csv,.json,.vtt,.srt,.log,text/*"
          onChange={e => {const doc=e.target.files?.[0]; if (doc && !pending) void upload(doc); e.target.value=''}}/>
        <button className="btn ins-plain" type="button" disabled={pending} onClick={() => file.current?.click()}>
          <FileText size={16}/>{reading ? 'Reading…' : 'Import text'}
        </button>
      </div>
      {source === 'Voice' && <p role="status">{voice.problem || (voice.listening ? 'Listening… Stop to review and save.' :
        'Browser dictation may send audio to your speech provider. Atlas saves the transcript only.')}</p>}
      {source === 'Document' && <p>{i18n.t(strings.atlas.insight.importUpTo100KBOfPlainText)}</p>}
      {(target || system) && <div className="ins-row">
        {target && <button type="button" className="btn" disabled={locked} onClick={() => setTarget(undefined)}>{target.name}<X size={14}/></button>}
        {system && <button type="button" className="btn" disabled={locked} onClick={() => setSystem(undefined)}>{system.name}<X size={14}/></button>}
      </div>}
      <details open={source === 'Agent' || source === 'Document' || source === 'Conversation'}>
        <summary>{i18n.t(strings.atlas.insight.sourceDetailsOptional)}</summary>
        <div className="ins-pair">
          <label className="field">{i18n.t(strings.atlas.insight.authorOrAgent)}<input disabled={locked} value={author} maxLength={100} onChange={e => setAuthor(e.target.value)}/></label>
          <label className="field">{i18n.t(strings.atlas.insight.reference)}<input disabled={locked} value={reference} maxLength={500} placeholder={i18n.t(strings.atlas.insight.fileLinkOrConversation)}
            onChange={e => setReference(e.target.value)}/></label>
        </div>
      </details>
      {problem && <p className="ins-warning" role="alert">{problem}</p>}
      <div className="ins-row ins-footer">
        <small className="muted">{target || system ? 'Remove links to leave unfiled.' : 'Saved unfiled. Add structure later.'}</small>
        <button type="submit" className="btn primary push" disabled={pending || !hasText(body)}>{i18n.t(strings.atlas.insight.saveThought)}</button>
      </div>
    </form>
  </Modal>
}
