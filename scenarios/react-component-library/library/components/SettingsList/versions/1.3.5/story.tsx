import { SettingsList, type SettingsListProps } from "./SettingsList";

type Args = Omit<SettingsListProps, "children">;

/**
 * SettingsList is a compound: its rows are children, which JSON args cannot
 * carry. Each specimen is a fixed set of rows and forwards the list's own props
 * (variant, density, layout) from args, so the stories vary the component and
 * not the content.
 */
export function Voice({ args }: { args: Args }) {
  return (
    <SettingsList {...args}>
      <SettingsList.Intro
        eyebrow="Speech recognition"
        title="Voice input"
        description="Control voice capture preferences."
      />
      <SettingsList.Group label="Capture">
        <SettingsList.Row
          label="Voice input"
          hint="Enable speech-to-text controls."
          control="compact"
        >
          <button type="button">On</button>
        </SettingsList.Row>
        <SettingsList.Row
          label="Enrollment"
          hint="Arbitrary composed content remains supported."
          control="wide"
        >
          <div>Enrollment panel</div>
        </SettingsList.Row>
      </SettingsList.Group>
    </SettingsList>
  );
}

const icon = <span aria-hidden="true">●</span>;

export function Navigable({ args }: { args: Args }) {
  return (
    <SettingsList {...args}>
      <SettingsList.Group label="Services">
        <SettingsList.Row
          label="Voice"
          hint="Dictation and read-aloud"
          leading={icon}
          onSelect={() => undefined}
        >
          <span>Ready</span>
        </SettingsList.Row>
        <SettingsList.Row label="Grok" hint="Not installed" leading={icon}>
          <button type="button">Install</button>
        </SettingsList.Row>
        <SettingsList.Row
          label="Remote terminals"
          hint="Off"
          leading={icon}
          onSelect={() => undefined}
        >
          <button type="button">Start</button>
        </SettingsList.Row>
      </SettingsList.Group>
    </SettingsList>
  );
}

export function Controls({ args }: { args: Args }) {
  return (
    <SettingsList {...args}>
      <SettingsList.Group>
        <SettingsList.Row label="Drawer side" hint="Choose where menus open." control="block">
          <button type="button">Left</button>
        </SettingsList.Row>
      </SettingsList.Group>
    </SettingsList>
  );
}

export function Bare({ args }: { args: Args }) {
  return (
    <SettingsList {...args}>
      <SettingsList.Intro title="Voice input" description="Nothing to configure yet." />
      <SettingsList.Group label="Capture">{null}</SettingsList.Group>
    </SettingsList>
  );
}

export function Verbose({ args }: { args: Args }) {
  return (
    <SettingsList {...args}>
      <SettingsList.Group label="Capture">
        <SettingsList.Row
          label="A deliberately long setting label that must wrap without clipping, followed by an unbroken token: https://example.test/settings/0123456789abcdef0123456789abcdef0123456789abcdef"
          hint="Its hint is long as well, so both lines have to wrap inside a phone-width list: https://example.test/hints/0123456789abcdef0123456789abcdef0123456789abcdef"
        >
          <button type="button">Change</button>
        </SettingsList.Row>
      </SettingsList.Group>
    </SettingsList>
  );
}
