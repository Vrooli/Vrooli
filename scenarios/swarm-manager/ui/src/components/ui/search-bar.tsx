import type { ComponentPropsWithoutRef } from "react";
import { SearchInput } from "@vrooli/react-component-library/SearchInput/1";

export type SearchBarProps = ComponentPropsWithoutRef<typeof SearchInput> & {
  widthClass?: string;
};

export function SearchBar({
  widthClass = "flex-1 sm:w-80",
  className,
  ...props
}: SearchBarProps) {
  const ariaLabel =
    props["aria-label"] ?? (typeof props.placeholder === "string" ? props.placeholder : "Search");

  return (
    <div className={widthClass}>
      <SearchInput
        className={className}
        aria-label={ariaLabel}
        {...props}
      />
    </div>
  );
}
