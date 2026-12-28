import type { PieceProduct } from './Piece';

/**
 * The live demos a published page may name with `renderer_ref`. Each is one of
 * a product's own components; the page's copy stays in the published content.
 */
export interface Exhibit {
  product: PieceProduct; piece: string; appKey: string;
  /** `opening` sits beside the page's first heading; the rest get a section each. */
  place: 'opening' | 'section';
}
const aquila = (piece: string, place: Exhibit['place'] = 'section'): Exhibit => ({ product: 'aquila', piece, appKey: 'web-console', place });
const vega = (piece: string, place: Exhibit['place'] = 'section'): Exhibit => ({ product: 'vega', piece, appKey: 'system-monitor', place });
const worlds = (piece: string, place: Exhibit['place'] = 'section'): Exhibit => ({ product: 'worlds', piece, appKey: 'prompt-manager', place });

export const EXHIBITS = {
  'aquila-evening': aquila('evening'), 'aquila-launcher': aquila('launcher', 'opening'), 'aquila-browser': aquila('browser'),
  'aquila-pane': aquila('pane'), 'aquila-workspace': aquila('workspace'), 'aquila-files': aquila('files'), 'aquila-voice': aquila('voice'), 'aquila-tab': aquila('tab'),
  'vega-fleet': vega('fleet', 'opening'), 'vega-tonight': vega('tonight'), 'vega-overview': vega('overview'), 'vega-heatmap': vega('heatmap'),
  'worlds-question': worlds('island'), 'worlds-sea': worlds('island', 'opening'), 'worlds-roster': worlds('roster', 'opening'),
  'worlds-stroll': worlds('island'), 'worlds-orbit': worlds('island'),
} as const satisfies Record<string, Exhibit>;
export type ExhibitName = keyof typeof EXHIBITS;

export const isExhibit = (name: string): name is ExhibitName => Object.prototype.hasOwnProperty.call(EXHIBITS, name);
