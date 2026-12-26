/** Shared by live input, passive recording and their page-side checks. */
export const FIELD_POLICY = {
  privateRegion: '[data-private],[data-sensitive],[data-redact="true"],[data-capture="redact"]',
  hints: ['autocomplete', 'name', 'id', 'placeholder', 'aria-label'],
  privateHint:
    /password|passwd|passcode|one[-_ ]?time|(?:^|[^a-z])(?:otp|pin|cvv|cvc)(?:$|[^a-z])|security[-_ ]?code|verification[-_ ]?code|cc-|card[-_ ]?number|api[-_ ]?key|access[-_ ]?token|secret/
      .source,
};
