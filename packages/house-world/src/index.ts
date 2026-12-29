/** A house drawn from plain data. It knows no app and makes no request. */
export * from './types.js';
export { houses, places, kinds, jobs, type WorldItem } from './catalog.js';
export { planRooms, roomWidth, START_SIZE, COLUMN, FLOOR_HEIGHT } from './layout.js';
export { KEYS, TOOLS } from './scene/cellar.js';
export { MANY } from './scene/model.js';
export { createWorld, THUMB_LIMIT } from './world.js';
export { flatThumbnail } from './flat/painter.js';
