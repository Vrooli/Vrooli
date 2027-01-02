/** The address of each page. */
export const paths = {
  home: "/",
  more: "/get-more",
  costs: "/costs",
  accounts: "/accounts",
  /** An id can hold slashes and colons, so it is always escaped. */
  computer: (id: string) => `/computers/${encodeURIComponent(id)}`,
};
