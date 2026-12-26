package keycatalog

// GmailHealthEvidenceNote explains the evidence boundary for the Hub's
// OAuth-backed Gmail connector, which is not part of the API-key catalog.
const GmailHealthEvidenceNote = "OAuth grant and refresh storage are tracked separately; live mailbox access is verified only by an authorized bound operation, not a background check."
