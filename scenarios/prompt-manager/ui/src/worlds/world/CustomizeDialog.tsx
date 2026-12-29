import { Heart, Lock } from 'lucide-react'
import { Dialog } from '@vrooli/react-component-library/Dialog/1'
import { landscapes, type LandscapeId } from '@/world/hud/islands/landscape'
import { dances, objects, skins, type WorldCustomization } from './customization'
import meadow from '@/assets/islands/meadow.webp'
import orbit from '@/assets/islands/orbit.webp'

export type CustomizeTab = 'worlds' | 'skins' | 'dances' | 'objects'

const tabs: Array<{ id: CustomizeTab; label: string }> = [
  { id: 'worlds', label: 'Worlds' },
  { id: 'skins', label: 'Skins' },
  { id: 'dances', label: 'Dances' },
  { id: 'objects', label: 'Objects' },
]

export interface CustomizeDialogProps {
  tab: CustomizeTab
  onTabChange: (tab: CustomizeTab) => void
  world: LandscapeId
  previewWorld: LandscapeId | null
  customization: WorldCustomization
  supporter: boolean
  onClose: () => void
  onSelectWorld: (world: LandscapeId) => void
  onPreviewWorld: (world: LandscapeId | null) => void
  onUpdate: (patch: Partial<WorldCustomization>) => void
  onSupport: () => void
}

export function CustomizeDialog({
  tab, onTabChange, world, previewWorld, customization, supporter,
  onClose, onSelectWorld, onPreviewWorld, onUpdate, onSupport,
}: CustomizeDialogProps) {
  const shownWorld = previewWorld ?? world
  const worldImage = (id: LandscapeId) => id === 'orbit' ? orbit : meadow
  return (
    <Dialog open onClose={onClose} title="Customize" closeLabel="Close customize" fullScreenMobile
      panelClassName="pm-world-dialog pm-customize-dialog">
      <div className="pm-world-customize">
        <div className="pm-world-tabs" role="tablist" aria-label="Customize sections">
          {tabs.map(item => (
            <button key={item.id} type="button" role="tab" aria-selected={tab === item.id}
              onClick={() => onTabChange(item.id)}>{item.label}</button>
          ))}
        </div>
        <div className="pm-world-tab-panel" role="tabpanel" aria-label={tabs.find(item => item.id === tab)?.label}>
          {tab === 'worlds' && (
            <ul className="pm-world-choice-list">
              {landscapes.map(item => {
                const selected = shownWorld === item.id
                const locked = !item.included && !supporter
                return (
                  <li key={item.id}>
                    <button type="button" className="pm-world-choice-row" data-selected={selected || undefined}
                      aria-pressed={selected}
                      onClick={() => {
                        if (locked) onPreviewWorld(selected ? null : item.id)
                        else { onPreviewWorld(null); onSelectWorld(item.id) }
                      }}>
                      <span className="pm-world-choice-thumb" data-world-thumb={item.id}>
                        <img src={worldImage(item.id)} alt="" />
                      </span>
                      <span className="pm-world-choice-copy">
                        <strong>{item.name}</strong>
                        <small>{item.description}</small>
                      </span>
                      {locked ? (
                        <span className="pm-world-support-badge"><Heart size={13} aria-hidden="true" />Supporter</span>
                      ) : selected ? (
                        <span className="pm-world-choice-check" aria-hidden="true">✓</span>
                      ) : (
                        <span className="pm-world-choice-chevron" aria-hidden="true">›</span>
                      )}
                    </button>
                  </li>
                )
              })}
            </ul>
          )}
          {tab === 'skins' && (
            <ul className="pm-world-choice-list pm-world-compact-list">
              {skins.map(item => {
                const selected = customization.skin === item.id
                const locked = !item.included && !supporter
                return (
                  <li key={item.id}>
                    <button type="button" className="pm-world-choice-row" data-selected={selected || undefined}
                      aria-pressed={selected} disabled={locked}
                      onClick={() => onUpdate({ skin: item.id })}>
                      <span className="pm-world-skin-swatch" style={{ background: item.swatch }} aria-hidden="true" />
                      <span className="pm-world-choice-copy">
                        <strong>{item.name}</strong>
                        <small>{item.description}</small>
                      </span>
                      {locked ? <span className="pm-world-support-badge"><Lock size={12} aria-hidden="true" />Supporter</span>
                        : selected ? <span className="pm-world-choice-check" aria-hidden="true">✓</span> : null}
                    </button>
                  </li>
                )
              })}
            </ul>
          )}
          {tab === 'dances' && (
            <ul className="pm-world-choice-list pm-world-compact-list">
              {dances.map(item => {
                const selected = customization.dance === item.id
                const locked = !item.included && !supporter
                return (
                  <li key={item.id}>
                    <button type="button" className="pm-world-choice-row" data-selected={selected || undefined}
                      aria-pressed={selected} disabled={locked}
                      onClick={() => onUpdate({ dance: item.id })}>
                      <span className="pm-world-dance-dot" data-dance-preview={item.id} aria-hidden="true">♪</span>
                      <span className="pm-world-choice-copy">
                        <strong>{item.name}</strong>
                        <small>{item.description}</small>
                      </span>
                      {locked ? <span className="pm-world-support-badge"><Lock size={12} aria-hidden="true" />Supporter</span>
                        : selected ? <span className="pm-world-choice-check" aria-hidden="true">✓</span> : null}
                    </button>
                  </li>
                )
              })}
            </ul>
          )}
          {tab === 'objects' && (
            <ul className="pm-world-choice-list pm-world-compact-list">
              {objects.map(item => {
                const selected = customization.objects.includes(item.id)
                const locked = !item.included && !supporter
                return (
                  <li key={item.id}>
                    <button type="button" className="pm-world-choice-row" data-selected={selected || undefined}
                      aria-pressed={selected} disabled={locked}
                      onClick={() => onUpdate({
                        objects: selected
                          ? customization.objects.filter(id => id !== item.id)
                          : [...customization.objects, item.id],
                      })}>
                      <span className="pm-world-object-dot" aria-hidden="true" />
                      <span className="pm-world-choice-copy">
                        <strong>{item.name}</strong>
                        <small>{item.description}</small>
                      </span>
                      {locked ? <span className="pm-world-support-badge"><Lock size={12} aria-hidden="true" />Supporter</span>
                        : <span className="pm-world-choice-check" data-off={!selected} aria-hidden="true">{selected ? '✓' : '○'}</span>}
                    </button>
                  </li>
                )
              })}
            </ul>
          )}
        </div>
        {previewWorld && previewWorld !== world && (
          <p className="pm-world-preview-note" role="status">
            Previewing {landscapes.find(item => item.id === previewWorld)?.name}. Your saved world stays {landscapes.find(item => item.id === world)?.name}.
          </p>
        )}
        <div className="pm-world-customize-footer">
          <button type="button" className="pm-world-support-button" onClick={onSupport}>
            <Heart size={16} aria-hidden="true" />Support the project
          </button>
        </div>
      </div>
    </Dialog>
  )
}
