import { SearchInput, type SearchInputProps } from "./SearchInput";

type StoryArgs = Omit<
  SearchInputProps,
  | "onRetry"
  | "onSearch"
  | "onSubmit"
  | "onChange"
  | "onValueChange"
  | "className"
  | "style"
  | "testId"
>;

type StoryProps = {
  args: StoryArgs;
  log: (name: string, ...eventArgs: unknown[]) => void;
};

/** A failed search offers its retry only when the owner supplies one. */
export function Retryable({ args, log }: StoryProps) {
  return <SearchInput {...args} onRetry={() => log("retry")} />;
}
