import { browserChoice } from '@/hooks/browserChoice'

export const landscapes = [
  { id: 'meadow', name: 'Meadow Isles', description: 'Cherry trees and a riverside mill.', included: true },
  { id: 'orbit', name: 'Starfall Station', description: 'A lunar observatory above the violet clouds.', included: true },
  { id: 'honeywood', name: 'Honeywood', description: 'Autumn in the valley, with apricot trees and copper hills.', included: false },
] as const

export type LandscapeId = (typeof landscapes)[number]['id']

export const landscape = browserChoice('prompt-manager.landscape', landscapes.map(item => item.id), 'meadow')
