/** The houses, places, room kinds and jobs there are, as data a screen can list. */
import type { HouseId, JobId, KindId, PlaceId } from './types.js';

export interface WorldItem<Id extends string> {
  id: Id;
  name: string;
  /** One short line about it. */
  say: string;
  /** Open to everyone. The rest come with supporting Vrooli. */
  free: boolean;
}

const item = <Id extends string>(id: Id, name: string, say: string, free = false): WorldItem<Id> => ({ id, name, say, free });

export const houses: readonly WorldItem<HouseId>[] = [
  item('town', 'Town house', 'Brick, tiles and window boxes', true),
  item('log', 'Log house', 'Logs, a stone chimney, a deep roof', true),
  item('tree', 'Treehouse', 'A room on every branch'),
  item('castle', 'Castle', 'Towers, flags and a proper gate'),
  item('burrow', 'Burrow', 'Under the hill, where rabbits live'),
  item('light', 'Lighthouse', 'Its lamp turns all night'),
  item('rocket', 'Rocket', 'Ready when you are'),
  item('pagoda', 'Pagoda', 'A roof on every floor'),
];

export const places: readonly WorldItem<PlaceId>[] = [
  item('hills', 'Rolling hills', 'Pines, meadow and fireflies', true),
  item('shore', 'The shore', 'Your windows shine on the water', true),
  item('snow', 'Snowfall', 'Mountains, a frozen lake, northern lights'),
  item('deep', 'The deep', 'Coral, kelp and curious fish'),
  item('moon', 'The Moon', 'Earth over your roof'),
  item('clouds', 'Above the clouds', 'A floating garden and slow balloons'),
  item('blossom', 'Blossom lake', 'Petals, lanterns and a red bridge'),
  item('desk', 'Someone’s desk', 'The whole house, on a table'),
];

const kind = (id: KindId, name: string) => ({ id, name });
export const kinds: readonly { id: KindId; name: string }[] = [
  kind('workbench', 'Code and tools'), kind('watch', 'Watching over things'), kind('search', 'Finding things out'),
  kind('books', 'Notes and knowledge'), kind('post', 'Mail and messages'), kind('paint', 'Pictures and design'),
  kind('film', 'Film'), kind('sound', 'Sound and voice'), kind('cook', 'Food'), kind('plan', 'Plans and time'),
  kind('bank', 'Money'), kind('vault', 'Keys and safety'), kind('lab', 'Trials and proof'),
  kind('garden', 'Home and nature'), kind('map', 'Places'), kind('press', 'Writing and publishing'),
  kind('store', 'Files and copies'), kind('wires', 'Connections'), kind('engine', 'Building and running'),
  kind('shop', 'Selling'), kind('crew', 'Agents and AI'), kind('play', 'Play'), kind('gadget', 'Devices'),
  kind('study', 'Everything else'),
];

export const jobs: readonly { id: JobId; name: string; short: string }[] = [
  { id: 'store', name: 'Storing things', short: 'Storing' },
  { id: 'think', name: 'Thinking', short: 'Thinking' },
  { id: 'speech', name: 'Hearing and speaking', short: 'Speaking' },
  { id: 'make', name: 'Music and film', short: 'Music' },
  { id: 'read', name: 'Reading and finding', short: 'Reading' },
  { id: 'link', name: 'Connecting', short: 'Connecting' },
  { id: 'whole', name: 'Whole programs', short: 'Programs' },
];
