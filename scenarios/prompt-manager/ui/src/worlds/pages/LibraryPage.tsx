import { useEffect, useMemo, useState } from 'react'
import { Link, useSearchParams } from 'react-router-dom'
import { useQuery } from '@tanstack/react-query'
import { BookOpen, Check, ChevronRight, Copy, Eye, FileText, MessagesSquare, Pin, PinOff, Plus, Search, Trash2 } from 'lucide-react'
import { PageFrame } from '../PageFrame'
import { useLocalProfile } from '@/components/account/localProfile'
import { example, readPrompts, renderPrompt, savePrompts, type Prompt } from '@/world/hud/promptTemplate'
import { getSkills } from '@/services/skillService'
import { readSkillPins, writeSkillPins } from '@/world/data/skillPins'
import { skillDetailPath } from '@/app/routes/route-paths'
import type { Skill } from '@/types'

type FolderFilter = Skill['folder'] | 'all'
const folderOptions: ReadonlyArray<{ id: FolderFilter; label: string }> = [
  { id: 'all', label: 'All' },
  { id: 'core', label: 'Core' },
  { id: 'scenario', label: 'Scenario' },
  { id: 'local', label: 'Local' },
  { id: 'drafts', label: 'Drafts' },
  { id: 'vendor', label: 'Vendor' },
]
const skillPageSize = 24

function load(profile: ReturnType<typeof useLocalProfile>['profile']) {
  if (!profile) return { saved: null as Prompt[] | null, draft: example }
  try {
    const saved = readPrompts(profile)
    return { saved, draft: saved[0] ?? example }
  } catch {
    return { saved: null, draft: example }
  }
}

export default function LibraryPage() {
  const { profile } = useLocalProfile()
  const [params] = useSearchParams()
  const [loadedScope, setLoadedScope] = useState(profile?.scope)
  const [saved, setSaved] = useState<Prompt[] | null>(() => load(profile).saved)
  const [draft, setDraft] = useState<Prompt>(() => load(profile).draft)
  const [values, setValues] = useState<Record<string, string>>({ models: 'Lark and Finch' })
  const [previewed, setPreviewed] = useState(true)
  const [notice, setNotice] = useState('')
  const [skillNotice, setSkillNotice] = useState('')
  const [skillQuery, setSkillQuery] = useState(params.get('query') ?? '')
  const initialFolder = params.get('folder')
  const [folderFilter, setFolderFilter] = useState<FolderFilter>(() =>
    folderOptions.some(option => option.id === initialFolder) ? initialFolder as FolderFilter : 'all')
  const [tagFilter, setTagFilter] = useState(params.get('tag') ?? '')
  const [pinnedOnly, setPinnedOnly] = useState(params.get('pinned') === '1')
  const [skillLimit, setSkillLimit] = useState(skillPageSize)
  const [pins, setPins] = useState<string[]>(() => profile ? readSkillPins(profile.storage) : [])
  const skillsQuery = useQuery({
    queryKey: ['library', 'skills'],
    queryFn: () => getSkills(),
    staleTime: 60_000,
    gcTime: 5 * 60_000,
    retry: false,
    refetchOnWindowFocus: false,
  })

  // Profiles can change after a local operator check; reload only then.
  if (profile?.scope !== loadedScope) {
    const next = load(profile)
    setLoadedScope(profile?.scope)
    setSaved(next.saved)
    setDraft(next.draft)
    setValues({ models: 'Lark and Finch' })
    setPreviewed(true)
    setNotice('')
    setSkillNotice('')
    setPins(profile ? readSkillPins(profile.storage) : [])
  }

  useEffect(() => { setSkillLimit(skillPageSize) }, [skillQuery, folderFilter, tagFilter, pinnedOnly])

  const skills = useMemo(() => skillsQuery.data ?? [], [skillsQuery.data])
  const pinSet = useMemo(() => new Set(pins), [pins])
  const folderCounts = useMemo(() => {
    const counts = new Map<FolderFilter, number>()
    counts.set('all', skills.length)
    for (const skill of skills) counts.set(skill.folder, (counts.get(skill.folder) ?? 0) + 1)
    return counts
  }, [skills])
  const tags = useMemo(() =>
    [...new Set(skills.flatMap(skill => skill.tags))].sort((a, b) => a.localeCompare(b)), [skills])
  const filteredSkills = useMemo(() => {
    const term = skillQuery.trim().toLowerCase()
    return skills.filter(skill => {
      if (pinnedOnly && !pinSet.has(skill.id)) return false
      if (folderFilter !== 'all' && skill.folder !== folderFilter) return false
      if (tagFilter && !skill.tags.includes(tagFilter)) return false
      if (!term) return true
      return [
        skill.name, skill.description, skill.content, skill.folder,
        skill.defaultScope ?? '', skill.origin?.kind ?? '', skill.origin?.sourceUrl ?? '',
        ...skill.tags, ...skill.modes,
      ].some(value => value.toLowerCase().includes(term))
    }).sort((a, b) =>
      Number(pinSet.has(b.id)) - Number(pinSet.has(a.id)) || a.name.localeCompare(b.name))
  }, [skills, skillQuery, folderFilter, tagFilter, pinnedOnly, pinSet])
  const visibleSkills = filteredSkills.slice(0, skillLimit)
  const hasSkillFilters = Boolean(skillQuery.trim() || folderFilter !== 'all' || tagFilter || pinnedOnly)
  const clearSkillFilters = () => {
    setSkillQuery('')
    setFolderFilter('all')
    setTagFilter('')
    setPinnedOnly(false)
  }
  const togglePin = (skillId: string) => {
    const next = pinSet.has(skillId) ? pins.filter(id => id !== skillId) : [skillId, ...pins]
    setPins(next)
    if (!profile) return
    try {
      writeSkillPins(profile.storage, next)
      setSkillNotice(pinSet.has(skillId) ? 'Skill unpinned on this device.' : 'Skill pinned on this device.')
    } catch {
      setSkillNotice('Pinned skills could not be saved on this device. They stay pinned for this visit.')
    }
  }

  const variables = renderPrompt(draft.body, new Map(Object.entries(values)))
  const previewText = previewed ? variables.text : ''
  const templateReady = draft.title.trim() && draft.body.trim() && !variables.missing.length

  const persist = () => {
    if (!profile || !saved || !templateReady) return
    const title = draft.title.trim()
    const next = saved.some(item => item.title.toLowerCase() === title.toLowerCase())
      ? saved.map(item => item.title.toLowerCase() === title.toLowerCase() ? { ...draft, title } : item)
      : [...saved, { ...draft, title }]
    try {
      const records = savePrompts(profile, saved, next)
      setSaved(records)
      setNotice('Template saved on this device.')
    } catch {
      setNotice('Couldn’t save. Copy your work before reloading to check for changes.')
    }
  }

  const openTemplate = (item: Prompt) => {
    setDraft(item)
    setPreviewed(true)
    setNotice('')
  }

  const removeTemplate = (title: string) => {
    if (!profile || !saved) return
    const next = saved.filter(item => item.title !== title)
    try {
      setSaved(savePrompts(profile, saved, next))
      if (draft.title === title) setDraft(example)
      setNotice('Template removed from this device.')
    } catch {
      setNotice('Couldn’t remove the template. Reload to check for changes.')
    }
  }

  const copy = async () => {
    if (!previewText) return
    try {
      await navigator.clipboard.writeText(previewText)
      setNotice('Copied. Paste it into your chat or agent.')
    } catch {
      setNotice('Select the preview text to copy it manually.')
    }
  }

  return (
    <PageFrame active="library">
      <div className="pm-worlds-page pm-worlds-page-wide">
        <div className="pm-worlds-eyebrow">Worlds / Personal</div>
        <h1>Library</h1>
        <p className="pm-worlds-subtitle">Reusable instructions, examples and skills. Browse the shared catalog or compose something new.</p>

        <div className="pm-library-layout">
          <div className="pm-library-primary">
            <section className="pm-worlds-card" aria-label="Skill library">
              <div className="pm-worlds-card-head">
                <div>
                  <h2>Skills and packs</h2>
                  <p>Search reusable instructions by name, tag, mode or content.</p>
                </div>
                {!skillsQuery.isPending && !skillsQuery.isError && (
                  <span className="pm-worlds-pill" role="status">
                    {filteredSkills.length} of {skills.length}
                  </span>
                )}
              </div>
              <div className="pm-library-catalog-tools">
                <div className="pm-worlds-search pm-library-search">
                  <Search size={18} aria-hidden="true" />
                  <input type="search" className="pm-library-search-input" placeholder="Search names, tags, modes and content"
                    aria-label="Search skills and packs" value={skillQuery}
                    onChange={event => setSkillQuery(event.target.value)} />
                  {skillQuery && <button type="button" className="pm-library-clear" onClick={() => setSkillQuery('')}>Clear</button>}
                </div>
              </div>
              {skillsQuery.isPending && <p className="pm-library-status" role="status">Loading skill library…</p>}
              {skillsQuery.isError && <p className="pm-worlds-error" role="alert">Couldn’t load the skill library right now. The full editor remains available.</p>}
              {!skillsQuery.isPending && !skillsQuery.isError && (
                <>
                  <div className="pm-library-filters" aria-label="Skill filters">
                    <div className="pm-worlds-segmented" role="tablist" aria-label="Skill folder">
                      {folderOptions.map(option => (
                        <button key={option.id} type="button" role="tab" aria-selected={folderFilter === option.id}
                          onClick={() => setFolderFilter(option.id)}>
                          {option.label} {folderCounts.get(option.id) ?? 0}
                        </button>
                      ))}
                    </div>
                    <div className="pm-library-filter-row">
                      <label className="pm-library-filter">
                        <span>Tag</span>
                        <select className="pm-worlds-select" aria-label="Filter skills by tag" value={tagFilter}
                          onChange={event => setTagFilter(event.target.value)}>
                          <option value="">Any tag</option>
                          {tags.map(tag => <option key={tag} value={tag}>{tag}</option>)}
                        </select>
                      </label>
                      <button type="button" className="pm-worlds-button" data-variant="quiet" aria-pressed={pinnedOnly}
                        onClick={() => setPinnedOnly(value => !value)}>
                        <Pin size={15} />Pinned only ({pins.length})
                      </button>
                      {hasSkillFilters && <button type="button" className="pm-worlds-button" data-variant="quiet"
                        onClick={clearSkillFilters}>Clear filters</button>}
                      <small className="pm-library-count" role="status">
                        {filteredSkills.length} of {skills.length} {skills.length === 1 ? 'skill' : 'skills'}
                      </small>
                    </div>
                  </div>
                  {filteredSkills.length === 0 && (
                    <p className="pm-library-status" role="status">
                      No skills match{skillQuery.trim() ? ` “${skillQuery.trim()}”` : ''} with these filters.
                    </p>
                  )}
                  {filteredSkills.length > 0 && (
                    <ul className="pm-library-skill-results" aria-label="Skill library results">
                      {visibleSkills.map(skill => {
                        const pinned = pinSet.has(skill.id)
                        const thirdParty = Boolean(skill.origin) || (skill.externalTools?.length ?? 0) > 0
                        return (
                          <li key={skill.id}>
                            <div className="pm-library-skill-card">
                              <Link to={skillDetailPath(skill.id)}>
                                <span className="pm-worlds-row-icon" aria-hidden="true"><BookOpen size={18} /></span>
                                <span className="pm-worlds-row-copy">
                                  <strong>{skill.name || skill.id}</strong>
                                  <small>{skill.description || 'No description'}</small>
                                  <span className="pm-library-badges">
                                    <span className="pm-worlds-pill">{skill.folder}</span>
                                    {skill.draft && <span className="pm-worlds-pill" data-tone="gold">Draft</span>}
                                    {skill.defaultScope && <span className="pm-worlds-pill" data-tone="info">Default scope</span>}
                                    {thirdParty && <span className="pm-worlds-pill" data-tone="lilac">Third-party</span>}
                                    {skill.origin?.kind && <span className="pm-worlds-pill">Source · {skill.origin.kind}</span>}
                                    {skill.externalTools && skill.externalTools.length > 0 && (
                                      <span className="pm-worlds-pill" data-tone="peach">
                                        {skill.externalTools.length} external {skill.externalTools.length === 1 ? 'tool' : 'tools'}
                                      </span>
                                    )}
                                    {skill.modes.slice(0, 3).map(mode => <span className="pm-worlds-pill" key={mode}>{mode}</span>)}
                                    {skill.tags.slice(0, 3).map(tag => <span className="pm-worlds-pill" key={tag}>#{tag}</span>)}
                                  </span>
                                </span>
                                <ChevronRight size={17} aria-hidden="true" />
                              </Link>
                              <button type="button" className="pm-library-pin" aria-pressed={pinned}
                                aria-label={`${pinned ? 'Unpin' : 'Pin'} ${skill.name || skill.id}`}
                                onClick={() => togglePin(skill.id)}>
                                {pinned ? <PinOff size={16} /> : <Pin size={16} />}
                              </button>
                            </div>
                          </li>
                        )
                      })}
                    </ul>
                  )}
                  {filteredSkills.length > visibleSkills.length && (
                    <div className="pm-library-more">
                      <button type="button" className="pm-worlds-button" data-variant="quiet"
                        onClick={() => setSkillLimit(limit => limit + skillPageSize)}>
                        Show more skills ({visibleSkills.length} of {filteredSkills.length})
                      </button>
                    </div>
                  )}
                  {skillNotice && <p className="pm-library-status" role="status">{skillNotice}</p>}
                </>
              )}
            </section>
          </div>

          <aside className="pm-library-side" aria-label="Create and reuse">
            <section className="pm-worlds-card" aria-label="Create something new">
              <div className="pm-worlds-card-head">
                <div>
                  <h2>Create</h2>
                  <p>Start from a blank skill or shape a new set from topics.</p>
                </div>
              </div>
              <div className="pm-library-create-list">
                <Link className="pm-worlds-row" to="/skills/new">
                  <span className="pm-worlds-row-icon" aria-hidden="true"><Plus size={20} /></span>
                  <span className="pm-worlds-row-copy">
                    <strong>New skill</strong>
                    <small>Create a reusable instruction skill in the full editor</small>
                  </span>
                  <ChevronRight aria-hidden="true" />
                </Link>
                <Link className="pm-worlds-row" to="/topics/new">
                  <span className="pm-worlds-row-icon" aria-hidden="true"><BookOpen size={20} /></span>
                  <span className="pm-worlds-row-copy">
                    <strong>Topic skill wizard</strong>
                    <small>Build a prompt set from topic branches</small>
                  </span>
                  <ChevronRight aria-hidden="true" />
                </Link>
              </div>
            </section>

            {saved && saved.length > 0 && (
              <section className="pm-worlds-card" aria-label="Saved prompt templates">
                <div className="pm-worlds-card-head">
                  <div>
                    <h2>Saved templates</h2>
                    <p>Local instructions you can reuse or copy into a chat.</p>
                  </div>
                  <button type="button" className="pm-worlds-button" data-variant="quiet"
                    onClick={() => { setDraft({ title: 'New template', body: '' }); setPreviewed(false); setNotice('') }}>
                    <Plus size={16} />New template
                  </button>
                </div>
                <ul className="pm-worlds-list pm-library-template-list">
                  {saved.map(item => (
                    <li key={item.title} className="pm-worlds-row">
                      <span className="pm-worlds-row-icon" aria-hidden="true"><FileText size={18} /></span>
                      <button type="button" className="pm-worlds-row-copy pm-library-template-open" onClick={() => openTemplate(item)}>
                        <strong>{item.title}</strong>
                        <small>{item.body.length.toLocaleString()} characters</small>
                      </button>
                      <button type="button" className="pm-library-template-remove" aria-label={`Remove ${item.title}`}
                        onClick={() => removeTemplate(item.title)}><Trash2 size={17} /></button>
                    </li>
                  ))}
                </ul>
              </section>
            )}

            <section className="pm-worlds-card pm-library-template" aria-label="Prompt template">
              <div className="pm-worlds-card-head">
                <div>
                  <h2>Prompt template</h2>
                  <p>Compose a reusable prompt and preview it with local variables.</p>
                </div>
              </div>
              <label className="pm-library-field">
                <span>Template name</span>
                <input className="pm-worlds-input" value={draft.title} maxLength={100}
                  onChange={event => { setDraft(current => ({ ...current, title: event.target.value })); setNotice('') }} />
              </label>
              <label className="pm-library-field">
                <span>Instructions</span>
                <textarea className="pm-worlds-input" rows={3} maxLength={20000} value={draft.body}
                  onChange={event => { setDraft(current => ({ ...current, body: event.target.value })); setNotice('') }} />
              </label>
              <p className="pm-library-hint">Use <code>{'{{name}}'}</code> for a variable. Only the name and instructions are saved.</p>
              {variables.variables.length > 0 && (
                <div className="pm-library-variables">
                  {variables.variables.map(name => (
                    <label className="pm-library-field" key={name}>
                      <span>{name} value</span>
                      <input className="pm-worlds-input" value={values[name] ?? ''}
                        onChange={event => { setValues(current => ({ ...current, [name]: event.target.value })); setNotice('') }} />
                    </label>
                  ))}
                </div>
              )}
              <div className="pm-library-actions">
                <button type="button" className="pm-worlds-button" data-variant="quiet"
                  disabled={!variables.text.trim() || variables.missing.length > 0}
                  onClick={() => {
                    setPreviewed(true)
                    setNotice(variables.missing.length ? '' : 'Preview updated below.')
                    requestAnimationFrame(() => document.querySelector('.pm-library-preview')?.scrollIntoView({ block: 'nearest' }))
                  }}>
                  <Eye size={17} />Preview
                </button>
                <button type="button" className="pm-worlds-button" disabled={!saved || !profile || profile.temporary || !templateReady}
                  onClick={persist}>
                  <Check size={17} />Save locally
                </button>
              </div>
              {previewed && (
                <div className="pm-library-preview" aria-live="polite">
                  <div>
                    <output>{previewText}</output>
                    <button type="button" aria-label="Copy previewed prompt" onClick={() => void copy()}><Copy size={16} />Copy</button>
                  </div>
                </div>
              )}
              {variables.missing.length > 0 && previewed && <p className="pm-worlds-notice">Fill in {variables.missing.join(', ')} to preview.</p>}
              <p className="pm-library-status" role="status">
                {!saved ? 'Saved prompts could not be read. Existing data is untouched.' :
                  profile?.temporary ? 'Storage unavailable. You can still preview and copy a prompt.' :
                  notice}
              </p>
            </section>
          </aside>
        </div>

        <div className="pm-settings-links">
          <Link className="pm-worlds-button" data-variant="quiet" to="/chats" style={{ textDecoration: 'none' }}>
            <MessagesSquare size={17} />Return to chat
          </Link>
        </div>
      </div>
    </PageFrame>
  )
}
