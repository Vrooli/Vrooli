package monetization

import "time"

// CreditDoorReceiptValidity matches the maximum lifetime of an LPBS device
// credit key, which is also the longest period its public accounting receipts
// remain readable with that key.
const CreditDoorReceiptValidity = 30 * 24 * time.Hour
