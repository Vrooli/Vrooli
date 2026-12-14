/**
 * IconSelector - Icon picker for prompts.
 *
 * Displays a grid of available icons with search functionality.
 * Adapted from agent-inbox with prompt-relevant icon set.
 */

import { useState, useMemo, useRef, useEffect, useCallback, useLayoutEffect, type CSSProperties } from 'react'
import { Search } from 'lucide-react'
import { cn } from '@/lib/utils'
import { ICONS, getIcon } from '@/lib/icons'
import { Skeleton } from '@vrooli/react-component-library/Skeleton/1'

const menuPositionStyle = (position: { top: number; left: number; width: number }): CSSProperties => ({ '--menu-top': `${position.top}px`, '--menu-left': `${position.left}px`, '--menu-width': `${position.width}px` } as CSSProperties)

interface IconSelectorProps {
  value: string
  onChange: (value: string) => void
  disabled?: boolean
  isLoading?: boolean
  className?: string
}

/**
 * Icon selector component with dropdown picker.
 */
export function IconSelector({ value, onChange, disabled, isLoading, className }: IconSelectorProps) {
  const [isOpen, setIsOpen] = useState(false)
  const [search, setSearch] = useState('')
  const containerRef = useRef<HTMLDivElement>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const dropdownRef = useRef<HTMLDivElement>(null)
  const [position, setPosition] = useState<{ top: number; left: number; width: number }>({ top: 0, left: 0, width: 256 })

  // Filter icons by search
  const filteredIcons = useMemo(() => {
    if (!search.trim()) return ICONS
    const lowerSearch = search.toLowerCase()
    return ICONS.filter((i) => i.name.toLowerCase().includes(lowerSearch))
  }, [search])

  // Get current icon
  const CurrentIcon = getIcon(value)

  // Handle click outside
  const handleClickOutside = useCallback((event: MouseEvent) => {
    if (containerRef.current && !containerRef.current.contains(event.target as Node)) {
      setIsOpen(false)
    }
  }, [])

  // Handle escape key
  const handleEscape = useCallback((event: KeyboardEvent) => {
    if (event.key === 'Escape') {
      setIsOpen(false)
    }
  }, [])

  useEffect(() => {
    if (isOpen) {
      document.addEventListener('mousedown', handleClickOutside)
      document.addEventListener('keydown', handleEscape)
    }
    return () => {
      document.removeEventListener('mousedown', handleClickOutside)
      document.removeEventListener('keydown', handleEscape)
    }
  }, [isOpen, handleClickOutside, handleEscape])

  // Reset search when opening
  useEffect(() => {
    if (isOpen) {
      setSearch('')
    }
  }, [isOpen])

  useLayoutEffect(() => {
    if (!isOpen || !triggerRef.current) return

    const trigger = triggerRef.current.getBoundingClientRect()
    const viewportWidth = window.innerWidth
    const viewportHeight = window.innerHeight
    const width = viewportWidth < 640 ? viewportWidth - 16 : Math.min(320, viewportWidth - 16)
    const estimatedHeight = Math.min(dropdownRef.current?.scrollHeight ?? 360, viewportHeight - 16)

    let left = trigger.left
    let top = trigger.bottom + 4

    if (left + width > viewportWidth - 8) {
      left = viewportWidth - width - 8
    }
    if (left < 8) {
      left = 8
    }

    if (top + estimatedHeight > viewportHeight - 8) {
      top = Math.max(8, trigger.top - estimatedHeight - 4)
    }

    setPosition({ top, left, width })
  }, [isOpen, filteredIcons.length, value])

  if (isLoading) {
    return <Skeleton className={cn('!min-h-0 !min-w-0 w-10 h-10 rounded-lg', className)} />
  }

  return (
    <div ref={containerRef} className={cn('relative', className)}>
      {/* Trigger button */}
      <button
        ref={triggerRef}
        type="button"
        onClick={() => !disabled && setIsOpen(!isOpen)}
        disabled={disabled}
        className={cn(
          'flex items-center justify-center w-10 h-10 rounded-lg border border-white/10',
          'bg-app-surface hover:bg-app-surface transition-colors',
          disabled && 'opacity-50 cursor-not-allowed'
        )}
        title="Select icon"
      >
        <CurrentIcon className="h-5 w-5 text-app-muted-foreground" />
      </button>

      {/* Dropdown */}
      {isOpen && (
        <div
          ref={dropdownRef}
          style={menuPositionStyle(position)}
          className={cn(
            'fixed top-[var(--menu-top)] left-[var(--menu-left)] w-[var(--menu-width)] max-w-[calc(100vw-16px)] max-h-[calc(100vh-16px)] z-50 p-2 overflow-y-auto',
            'bg-app-surface border border-white/10 rounded-lg shadow-xl',
            'animate-in fade-in-0 zoom-in-95 duration-100'
          )}
        >
          {/* Search input */}
          <div className="relative mb-2">
            <Search className="absolute left-2 top-1/2 -translate-y-1/2 h-4 w-4 text-app-muted-foreground" />
            <input
              type="text"
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Search icons..."
              className={cn(
                'w-full pl-8 pr-3 py-1.5 text-sm',
                'bg-app-surface border border-white/10 rounded-md',
                'text-white placeholder:text-app-muted-foreground',
                'focus:outline-none focus:ring-2 focus:ring-app-focus'
              )}
              autoFocus
            />
          </div>

          {/* Icon grid */}
          <div className="grid grid-cols-6 gap-1 max-h-48 overflow-y-auto">
            {filteredIcons.map(({ name, icon: Icon }) => (
              <button
                key={name}
                type="button"
                onClick={() => {
                  onChange(name)
                  setIsOpen(false)
                }}
                className={cn(
                  'flex items-center justify-center w-9 h-9 rounded',
                  'hover:bg-white/10 transition-colors',
                  value === name ? 'bg-app-primary/30 text-app-primary' : 'text-app-muted-foreground'
                )}
                title={name}
              >
                <Icon className="h-4 w-4" />
              </button>
            ))}
          </div>

          {filteredIcons.length === 0 && (
            <p className="text-sm text-app-muted-foreground text-center py-2">No icons found</p>
          )}

          {/* Clear button */}
          {value && (
            <button
              type="button"
              onClick={() => {
                onChange('')
                setIsOpen(false)
              }}
              className="w-full mt-2 px-2 py-1 text-xs text-app-muted-foreground hover:text-white hover:bg-white/5 rounded transition-colors"
            >
              Clear icon
            </button>
          )}
        </div>
      )}
    </div>
  )
}
