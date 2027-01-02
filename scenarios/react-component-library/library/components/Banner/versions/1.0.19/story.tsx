import {
  BannerRegion,
  type BannerAction,
  type BannerDescriptor,
  type BannerRegionProps,
} from "./Banner";

/** A notice as plain data: callbacks cannot travel in args, so the specimen supplies them. */
type FixtureBanner = Omit<BannerDescriptor, "actions" | "icon" | "onDismiss"> & {
  actions?: readonly Omit<BannerAction, "icon" | "onSelect">[];
};
type StoryProps = { args: Omit<BannerRegionProps, "banners"> & { banners: FixtureBanner[] } };

const noop = () => undefined;

/** The region, with every action wired to a no-op selection handler. */
export function Region({ args }: StoryProps) {
  const banners = args.banners.map((banner) => ({
    ...banner,
    actions: banner.actions?.map((action) => ({ ...action, onSelect: noop })),
  }));
  return <BannerRegion {...args} banners={banners} />;
}
