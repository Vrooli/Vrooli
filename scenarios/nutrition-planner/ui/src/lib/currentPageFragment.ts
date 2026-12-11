// The deployed app uses a base URL for assets. An unqualified fragment
// resolves against that base URL rather than against the current route.
export function currentPageFragment(target: string): string {
  const { pathname, search } = window.location;
  return `${pathname}${search}#${encodeURIComponent(target)}`;
}
