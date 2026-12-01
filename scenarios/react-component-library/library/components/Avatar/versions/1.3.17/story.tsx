import { Avatar, AvatarGroup, type AvatarProps } from "./Avatar";

const image =
  "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 120 120'%3E%3Cdefs%3E%3ClinearGradient id='g' x1='0' x2='1'%3E%3Cstop stop-color='%2338bdf8'/%3E%3Cstop offset='1' stop-color='%237c3aed'/%3E%3C/linearGradient%3E%3C/defs%3E%3Crect width='120' height='120' fill='url(%23g)'/%3E%3Ccircle cx='60' cy='47' r='23' fill='white' fill-opacity='.8'/%3E%3Cpath d='M18 116c4-29 20-42 42-42s38 13 42 42' fill='white' fill-opacity='.8'/%3E%3C/svg%3E";

type StoryProps = { args: Omit<AvatarProps, "src"> };

/** Avatar with every story arg applied; a loaded image is the only fixed part. */
export function Person({ args }: StoryProps) {
  return <Avatar {...args} src={image} />;
}

/** A group of four avatars with a visible cap of three, so the overflow count shows. */
export function Group({ args }: StoryProps) {
  return (
    <AvatarGroup maxVisible={3} label="Reviewers">
      <Avatar {...args} name="Maya Chen" src={image} />
      <Avatar {...args} name="Ravi Shah" src={image} presence={undefined} />
      <Avatar {...args} name="Ada Lovelace" src={image} presence="away" />
      <Avatar {...args} name="Noah Williams" src={image} presence={undefined} />
    </AvatarGroup>
  );
}
