import {
  useViewportEnvironment,
  ViewportEnvironmentProvider,
  type ViewportEnvironmentSnapshot,
} from "./useViewportEnvironment";

/** The smallest consumer of the hook: what it reads, as data attributes and text. */
function Readout() {
  const viewport = useViewportEnvironment();
  return (
    <output
      data-rcl-viewport-environment
      data-layout-width={String(viewport.layoutWidth)}
      data-visible-height={String(viewport.visibleHeight)}
      data-keyboard-visible={String(viewport.keyboardVisible)}
      data-offset-left={String(viewport.offsetLeft)}
      style={{ display: "block", overflowWrap: "anywhere" }}
    >
      {JSON.stringify(viewport)}
    </output>
  );
}

/** With a snapshot the provider overrides the browser; without one the readout reads the live viewport. */
export function Consumer({ args }: { args: { value?: ViewportEnvironmentSnapshot } }) {
  return args.value ? (
    <ViewportEnvironmentProvider value={args.value}>
      <Readout />
    </ViewportEnvironmentProvider>
  ) : (
    <Readout />
  );
}
