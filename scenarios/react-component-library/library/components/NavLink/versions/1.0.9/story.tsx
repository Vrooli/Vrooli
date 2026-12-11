import { NavLink, type NavLinkProps } from "./NavLink";

/** An icon is a React node, which args cannot carry. */
export function WithIcon({ args }: { args: NavLinkProps }) {
  return (
    <NavLink
      {...args}
      icon={
        <svg
          viewBox="0 0 24 24"
          fill="none"
          stroke="currentColor"
          strokeWidth={2}
          aria-hidden="true"
        >
          <path d="M3 11 12 3l9 8M5 10v10h14V10" />
        </svg>
      }
    />
  );
}
