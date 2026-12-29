import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { Dialog } from "./parts";
export function TailscaleSetup({ close }: { close: () => void }) {
  const { t } = useTranslation();
  return (
    <Dialog
      title={t(strings.remote.connectYourDevices)}
      detail={t(strings.remote.useTailscaleSeparatelyOnBothDevices)}
      close={close}
    >
      <ol
        style={{ listStyle: "decimal", paddingInlineStart: "1.5rem" }}
        className="stack"
      >
        <li>
          <a
            href="https://tailscale.com/download"
            target="_blank"
            rel="noreferrer"
            className="link"
          >
            {t(strings.remote.installTailscale)}
          </a>{" "}
          {t(strings.remote.onTheHostAndYourOther)}
        </li>
        <li>
          {t(strings.remote.signInOnBothCheckThe)}{" "}
          <a
            href="https://login.tailscale.com/admin/machines"
            target="_blank"
            rel="noreferrer"
            className="link"
          >
            {t(strings.remote.yourTailscaleAccount)}
          </a>
          .
        </li>
        <li>{t(strings.remote.useTheAppSPrivateNetwork)}</li>
      </ol>
      <details>
        <summary>{t(strings.remote.deviceMissing)}</summary>
        {t(strings.remote.checkBothDevicesAreOnlineUsing)}
      </details>
      <button className="primary" onClick={close}>
        {t(strings.remote.done)}
      </button>
    </Dialog>
  );
}
