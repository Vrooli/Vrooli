import { PageHeader } from "@vrooli/react-component-library/PageHeader/2";

import { selectors } from "../consts/selectors";
import { strings } from "../consts/strings";
import { ChannelSetupWizard } from "../features/channels/ChannelSetupWizard";
import { useTranslation } from "../i18n";

/**
 * Channels — where a channel is connected.
 *
 * Email is the first channel and is already connected through a mailbox
 * account; this page adds the phone (messages) channel. The wizard below is
 * the reusable "connect a channel" surface: adding a channel means adding a
 * path to the step model, not another page.
 */
export function ChannelSetupPage() {
  const { t } = useTranslation();

  return (
    <section
      data-testid={selectors.pages.channels}
      aria-labelledby="channels-heading"
      className="flex flex-col gap-space-md"
    >
      <PageHeader
        headingId="channels-heading"
        title={t(strings.channels.title)}
        description={t(strings.channels.description)}
      />
      <ChannelSetupWizard />
    </section>
  );
}
