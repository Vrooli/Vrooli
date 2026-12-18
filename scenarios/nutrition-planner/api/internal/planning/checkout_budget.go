package planning

const (
	CheckoutBudgetIncomplete = "incomplete"
	CheckoutBudgetOver       = "over_budget"
	CheckoutBudgetWithin     = "within_budget"
)

// CheckoutBudgetReview is attached to one proposal. A saved plan never uses
// this snapshot to make a claim about current prices or stock.
type CheckoutBudgetReview struct {
	Amount       string   `json:"amount"`
	Currency     string   `json:"currency"`
	FromDate     string   `json:"fromDate"`
	ToDate       string   `json:"toDate"`
	Status       string   `json:"status"`
	KnownAmount  string   `json:"knownAmount,omitempty"`
	UnknownItems []string `json:"unknownItems,omitempty"`
	UnknownSlots int      `json:"unknownSlots,omitempty"`
}
