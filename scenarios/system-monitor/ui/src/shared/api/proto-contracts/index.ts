/** Compatibility facade for older callers. Production surfaces should import
 * their domain module directly so lazy routes do not pull unrelated schemas. */
export * from './json';
export * from './metrics-snapshot';
export * from './metrics-details';
export * from './alerts';
export * from './investigations';
export * from './settings';
export * from './scripts';
export * from './reports';
export * from './capacity';
