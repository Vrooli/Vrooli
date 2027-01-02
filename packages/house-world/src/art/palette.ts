/** The colours, wall papers and furnishing rules of the rooms. Shared by the flat and the solid drawing. */
import type { KindId } from '../types.js';

export interface RoomRule { must: string; may: string; wall: string; hat: Hat; pose: Pose }
export type Pose = 'stand' | 'type' | 'hold' | 'wave' | 'sit';
export type Hat = 'mast' | 'two' | 'chef' | 'phones' | 'cap' | 'hard' | 'leaf' | 'bow' | 'beret' | 'visor' | 'star';
/** wall, lower wall, three colours for things */
export type Palette = [string, string, string, string, string];

export const INK = '#241D40';

export const WOOD = '#B9713F';

export const WOOD2 = '#8E5230';

export const LIN = '#F6E9D2';

export const LAMP = '#FFD777';

export const MINT = '#8DF0DC';

/* wall, lower wall, three colours for things */
export const PAL: Palette[] = [['#2F8288', '#23686F', '#FFCF70', '#E8694F', '#F6E9D2'], ['#80589A', '#67447F', '#FFCF70', '#6FB7D6', '#E8694F'], ['#E4AE45', '#C98F2C', '#2F8288', '#E8694F', '#35508F'], ['#E79D96', '#CB7D77', '#35508F', '#FFCF70', '#2F7657'], ['#35508F', '#283E74', '#FFCF70', '#E8694F', '#8DF0DC'], ['#8DB59B', '#6F9A7F', '#E8694F', '#35508F', '#FFCF70'], ['#C4574B', '#A3443B', '#6FB7D6', '#FFCF70', '#F6E9D2'], ['#F0D9A8', '#D9BB7C', '#E8694F', '#2F7657', '#35508F'], ['#C9BCE6', '#A896CF', '#35508F', '#E8694F', '#2F8288'], ['#F2C9A6', '#D9A27B', '#2F8288', '#7A5290', '#E8694F'], ['#C77B4E', '#A35F39', '#6FB7D6', '#FFCF70', '#F6E9D2'], ['#46679E', '#365283', '#FFCF70', '#E29A94', '#8DF0DC'], ['#4B4380', '#3B3468', '#8DF0DC', '#FFCF70', '#E8694F'], ['#5FA8C4', '#4789A5', '#E8694F', '#FFCF70', '#35508F'], ['#3E6B5B', '#2F5547', '#FFCF70', '#E29A94', '#F6E9D2'], ['#D9D3EA', '#B9B0D6', '#80589A', '#E8694F', '#2F8288'], ['#B5CC8A', '#94AE69', '#7A5290', '#E8694F', '#35508F'], ['#9C3F5E', '#7E2F4A', '#FFCF70', '#6FB7D6', '#F6E9D2'], ['#BFD8EA', '#97BAD3', '#E8694F', '#35508F', '#2F7657'], ['#5B4636', '#463527', '#E4AE45', '#6FB7D6', '#E29A94'], ['#E9E1CF', '#CBBE9F', '#C4574B', '#2F8288', '#35508F'], ['#2B6E9E', '#205780', '#F6E9D2', '#FFCF70', '#E8694F'], ['#D98BA8', '#BC6D8C', '#2F8288', '#FFCF70', '#4B4380'], ['#74808F', '#5C6775', '#FFCF70', '#8DF0DC', '#E8694F']];

/* The kind of room: what it must have, what it may have, what hangs there, what its residents wear and do */
export const ROOM: Record<KindId, RoomRule> = {
  workbench: { must: 'desk bench', may: 'shelf server crates bin', wall: 'tools tube list win', hat: 'cap', pose: 'type' },
  watch: { must: 'screens radar', may: 'server chair plant lamp', wall: 'chart clock round curve', hat: 'visor', pose: 'stand' },
  search: { must: 'tele lens', may: 'globe shelf papers lamp', wall: 'night map notes curve', hat: 'mast', pose: 'wave' },
  books: { must: 'bigshelf lectern', may: 'chair lamp globe papers', wall: 'win pic clock ledge', hat: 'bow', pose: 'hold' },
  post: { must: 'cubby pillar', may: 'counter papers crates plant', wall: 'win flags notes clock', hat: 'cap', pose: 'hold' },
  paint: { must: 'easel draft', may: 'paints table plant papers', wall: 'pic tall win pic', hat: 'beret', pose: 'wave' },
  film: { must: 'camera projector', may: 'sofa crates lamp chair', wall: 'screen sign tall', hat: 'cap', pose: 'wave' },
  sound: { must: 'player piano', may: 'speaker mic sofa shelf', wall: 'wave sign tall pic', hat: 'phones', pose: 'wave' },
  cook: { must: 'stove fridge', may: 'table plant shelf crates', wall: 'pans win ledge', hat: 'chef', pose: 'hold' },
  plan: { must: 'counter easelboard', may: 'desk plant papers lamp', wall: 'calendar clock notes win', hat: 'mast', pose: 'hold' },
  bank: { must: 'coins safe', may: 'safe papers lamp shelf', wall: 'chart curve clock win', hat: 'visor', pose: 'stand' },
  vault: { must: 'safe lockers', may: 'server papers crates lamp', wall: 'keys round sign clock', hat: 'hard', pose: 'stand' },
  lab: { must: 'lab scope', may: 'papers server shelf bin', wall: 'list chart win notes', hat: 'two', pose: 'hold' },
  garden: { must: 'greens tank', may: 'chair globe table lamp', wall: 'win round ledge pic', hat: 'leaf', pose: 'wave' },
  map: { must: 'globe maptable', may: 'tele papers shelf counter', wall: 'map round notes pic', hat: 'cap', pose: 'wave' },
  press: { must: 'press typer', may: 'papers desk bin shelf', wall: 'notes list flags win', hat: 'visor', pose: 'hold' },
  store: { must: 'stacks drawers', may: 'crates ladder papers bin', wall: 'clock list win notes', hat: 'hard', pose: 'hold' },
  wires: { must: 'board mast', may: 'server desk chair bin', wall: 'tube clock sign round', hat: 'phones', pose: 'wave' },
  engine: { must: 'gears boiler', may: 'server crates ladder bin', wall: 'chart tools clock tube', hat: 'hard', pose: 'stand' },
  shop: { must: 'till trolley', may: 'crates plant papers table', wall: 'flags win curve pic', hat: 'bow', pose: 'wave' },
  crew: { must: 'dock meet', may: 'table desk plant server', wall: 'tube round notes chart', hat: 'two', pose: 'wave' },
  play: { must: 'toys blocks', may: 'sofa crates plant speaker', wall: 'flags pic round sign', hat: 'star', pose: 'wave' },
  gadget: { must: 'rack phone', may: 'desk crates server lamp', wall: 'tools win chart sign', hat: 'mast', pose: 'type' },
  study: { must: 'sofa chair', may: 'shelf plant lamp papers', wall: 'pic win clock tall', hat: 'mast', pose: 'wave' },
};

