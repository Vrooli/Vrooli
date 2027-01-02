import { createContext } from 'react'
import { browserChoice } from '../../../hooks/browserChoice'

// Dialogs cover the world even when IntersectionObserver still sees its canvas.
export const PortraitCovered = createContext(false)
const motion = browserChoice('prompt-manager.portrait-motion', ['on','off'] as const, 'on')
export function usePortraitMotion() { return motion.useChoice() === 'on' }
export function setPortraitMotion(value:boolean) { return motion.set(value ? 'on' : 'off') }
