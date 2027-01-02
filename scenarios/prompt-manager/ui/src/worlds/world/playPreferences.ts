import { browserChoice } from '@/hooks/browserChoice'

/**
 * Local display and world-effect switches persisted per browser profile.
 * Gentle mode and agent motion live with their owning stores; these are the
 * browser-local controls surfaced from Settings and the world toolbar.
 */
export const worldPaused = browserChoice('prompt-manager.world-paused', ['false', 'true'] as const, 'false')
export const reduceMotion = browserChoice('prompt-manager.reduce-motion', ['false', 'true'] as const, 'false')
export const highContrast = browserChoice('prompt-manager.high-contrast', ['false', 'true'] as const, 'false')
export const keyboardHints = browserChoice('prompt-manager.keyboard-hints', ['true', 'false'] as const, 'true')
export const startView = browserChoice('prompt-manager.start-view', ['world', 'chats'] as const, 'world')
