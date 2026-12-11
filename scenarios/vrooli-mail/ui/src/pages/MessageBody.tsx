import type { MimePart } from "@vrooli/proto-types/vrooli-mail/v1/messages/messages_pb";
import { strings } from "../consts/strings";
import { useTranslation } from "../i18n";
import { plainText } from "../lib/mailContent";

// The fallback is server-derived text. Neither it nor source MIME is rendered as HTML.
export function MessageBody({ payload, htmlText, decodedText, decodedAvailable, unavailable }: { payload?: MimePart; htmlText?: string; decodedText?: string; decodedAvailable?: boolean; unavailable: string }) {
  const { t } = useTranslation();
  const plain = decodedAvailable === undefined ? plainText(payload) : decodedAvailable ? decodedText ?? "" : undefined;
  const derived = plain === undefined && !!htmlText;
  return <>{derived && <p className="follow-warning">{t(strings.capturedMail.htmlFallback)}</p>}<pre>{plain ?? (derived ? htmlText : unavailable)}</pre></>;
}
