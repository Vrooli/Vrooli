package integrations

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/vrooli/api-core/operatordecision"

	"notification-hub/internal/hub"
)

// DecisionRequestPattern subscribes the hub to every operator decision any
// scenario raises through Vrooli Events, for example
// agent_manager.effort.decision_requested.v1.
const (
	DecisionRequestPattern = "**.decision_requested.v1"
	// DecisionWithdrawalPattern routes every producer's withdrawal of its own
	// decision (operatordecision.DecisionWithdrawnSuffix) to the hub.
	DecisionWithdrawalPattern    = "**.decision_withdrawn.v1"
	DecisionWithdrawalEventType  = "agent_manager.run.decision_withdrawn.v1"
	RunApprovalDecisionEventType = "agent_manager.run.decision_requested.v1"
	// InvestigationWithdrawalEventType closes an investigation approval Ask
	// once the operator decided it in Agent Manager.
	InvestigationWithdrawalEventType       = "agent_manager.investigation.decision_withdrawn.v1"
	InvestigationApprovalDecisionEventType = "agent_manager.investigation.decision_requested.v1"
	// NotificationRequestPattern subscribes the hub to every domain-neutral
	// FYI notification any scenario raises through Vrooli Events, for example
	// personal_planner.reminder.notification.v1.
	NotificationRequestPattern   = "**.notification.v1"
	decisionRequestSuffix        = ".decision_requested.v1"
	decisionDefaultDeadline      = 24 * time.Hour
	decisionSensitivityLabel     = "private"
	maxDecisionQuestionLength    = 600
	maxDecisionSubjectLength     = 80
	maxDecisionRecommendationLen = 300
)

// DecisionWithdrawal is the exact lifecycle reference for a request that no
// longer needs a human decision. It is separate from answer payloads and has
// no answer or actor identity.
type DecisionWithdrawal struct {
	RequesterRef    string `json:"requester_ref"`
	SourceEventType string `json:"source_event_type"`
	Reason          string `json:"reason"`
}

// withdrawalRequestType pairs each withdrawal event with the one request type
// it may close, so a run withdrawal never closes an investigation Ask.
var withdrawalRequestType = map[string]string{
	DecisionWithdrawalEventType:      RunApprovalDecisionEventType,
	InvestigationWithdrawalEventType: InvestigationApprovalDecisionEventType,
}

func IsDecisionWithdrawal(eventType string) bool {
	_, ok := withdrawalRequestType[strings.TrimSpace(eventType)]
	return ok
}

func ParseDecisionWithdrawal(eventType string, raw json.RawMessage) (DecisionWithdrawal, error) {
	var withdrawal DecisionWithdrawal
	if err := json.Unmarshal(raw, &withdrawal); err != nil {
		return DecisionWithdrawal{}, fmt.Errorf("%w: decision withdrawal payload is not valid JSON", hub.ErrInvalidArgument)
	}
	withdrawal.RequesterRef = strings.TrimSpace(withdrawal.RequesterRef)
	withdrawal.SourceEventType = strings.TrimSpace(withdrawal.SourceEventType)
	withdrawal.Reason = strings.TrimSpace(withdrawal.Reason)
	_, validReason := hub.WithdrawalReasonText(withdrawal.SourceEventType, withdrawal.Reason)
	if withdrawal.RequesterRef == "" || len(withdrawal.RequesterRef) > 128 || withdrawal.SourceEventType != withdrawalRequestType[strings.TrimSpace(eventType)] || !validReason {
		return DecisionWithdrawal{}, fmt.Errorf("%w: decision withdrawal identity or reason is invalid", hub.ErrInvalidArgument)
	}
	return withdrawal, nil
}

// IsGenericDecisionWithdrawal reports whether an event type closes a producer's
// own decision by the generic contract: any `*.decision_withdrawn.v1` that is
// not one of Agent Manager's typed run/investigation withdrawals.
func IsGenericDecisionWithdrawal(eventType string) bool {
	eventType = strings.TrimSpace(eventType)
	return strings.HasSuffix(eventType, operatordecision.DecisionWithdrawnSuffix) && !IsDecisionWithdrawal(eventType)
}

// genericWithdrawalFacts is the producer contract for a
// `*.decision_withdrawn.v1` event.
type genericWithdrawalFacts struct {
	SubjectKey      string `json:"subject_key"`
	RequesterRef    string `json:"requester_ref"`
	SourceEventType string `json:"source_event_type"`
	Reason          string `json:"reason"`
	AssertedAt      string `json:"asserted_at"`
}

// ParseGenericDecisionWithdrawal turns a `*.decision_withdrawn.v1` event into a
// hub withdrawal. The request type defaults to the withdrawal type with its
// suffix swapped. Any source may close its own decisions; the source of the
// event is the owner the hub matches against.
func ParseGenericDecisionWithdrawal(sourceScenario, eventType string, raw json.RawMessage) (hub.SubjectWithdrawal, error) {
	var facts genericWithdrawalFacts
	if err := json.Unmarshal(raw, &facts); err != nil {
		return hub.SubjectWithdrawal{}, fmt.Errorf("%w: decision withdrawal payload is not valid JSON", hub.ErrInvalidArgument)
	}
	requestType := strings.TrimSpace(facts.SourceEventType)
	if requestType == "" {
		requestType = operatordecision.RequestEventTypeFor(eventType)
	}
	withdrawal := hub.SubjectWithdrawal{
		Source:          strings.TrimSpace(sourceScenario),
		SourceEventType: requestType,
		SubjectKey:      strings.TrimSpace(facts.SubjectKey),
		RequesterRef:    strings.TrimSpace(facts.RequesterRef),
		Reason:          strings.TrimSpace(facts.Reason),
	}
	if value := strings.TrimSpace(facts.AssertedAt); value != "" {
		asserted, err := time.Parse(time.RFC3339Nano, value)
		if err != nil {
			return hub.SubjectWithdrawal{}, fmt.Errorf("%w: asserted_at must be RFC 3339", hub.ErrInvalidArgument)
		}
		withdrawal.AssertedAt = asserted
	}
	return withdrawal, nil
}

// IsDecisionRequest reports whether an event type asks the operator for a
// structured decision.
func IsDecisionRequest(eventType string) bool {
	return strings.HasSuffix(strings.TrimSpace(eventType), decisionRequestSuffix)
}

// decisionFacts is the producer contract for *.decision_requested.v1. The
// producer supplies facts only; the hub owns the notification copy.
type decisionFacts struct {
	Subject              string            `json:"subject"`
	Question             string            `json:"question"`
	Options              []hub.AskOption   `json:"options"`
	Recommended          string            `json:"recommended"`
	RecommendationReason string            `json:"recommendation_reason"`
	DefaultAnswer        string            `json:"default_answer"`
	RetainDefault        bool              `json:"retain_default"`
	Reversible           bool              `json:"reversible"`
	Deadline             string            `json:"deadline"`
	Urgency              string            `json:"urgency"`
	ContextURL           string            `json:"context_url"`
	BigPicture           string            `json:"big_picture"`
	TechnicalDetails     string            `json:"technical_details"`
	Note                 string            `json:"note"`
	Correlation          map[string]string `json:"correlation"`
	// SubjectKey, ReassertWithinSeconds and AssertedAt are the decision-subject
	// fields (see operatordecision.Facts); all are optional.
	SubjectKey            string `json:"subject_key"`
	DecisionFamily        string `json:"decision_family"`
	DecisionCause         string `json:"decision_cause"`
	DecisionKind          string `json:"decision_kind"`
	ReassertWithinSeconds int64  `json:"reassert_within_seconds"`
	AssertedAt            string `json:"asserted_at"`
	// AcceptsContextRequests declares that the producer answers the operator's
	// questions by re-sending the decision under the same subject key.
	AcceptsContextRequests bool `json:"accepts_context_requests"`
	// ExplainerHTML is the decision's page (operatordecision.Facts.Explainer).
	ExplainerHTML string `json:"explainer_html"`
	// TemplateName and TemplateData are the Notification Hub kit contract. The
	// Hub renders them through the same schema-validated renderer used by direct
	// producer asks, then stores the result as the inline explainer attachment.
	TemplateName string         `json:"template_name"`
	TemplateData map[string]any `json:"template_data"`
	// Packet is the decision's ready-to-run packet path (operatordecision.Facts.Packet).
	Packet string `json:"packet"`
	// AnswerWindow is operatordecision.Facts.AnswerWindow: empty or
	// "until_answered" keeps an expired ask answerable once; "deadline" closes it.
	AnswerWindow string `json:"answer_window"`
	// Questions is the decision's answer form (operatordecision.Facts.Questions).
	// The Hub validates it as it does an agent's --form: a broken question is
	// dropped with a warning and the ask is still created. The answers return on
	// the resolved event's responses.
	Questions []hub.AskQuestion `json:"questions"`
}

// DecisionAskSpec turns a decision-request event into an ask. The event id is
// the idempotency key, so a redelivered or re-published event returns the
// same ask and sends nothing new.
func DecisionAskSpec(recipient, sourceScenario, eventType, eventID string, raw json.RawMessage, now time.Time) (hub.AskSpec, error) {
	return DecisionAskSpecWithDefaults(recipient, sourceScenario, eventType, eventID, raw, now, decisionSensitivityLabel, decisionDefaultDeadline)
}

// DecisionAskSpecWithDefaults is DecisionAskSpec with the operator-configured
// sensitivity label and default deadline threaded in. An empty sensitivity or a
// non-positive deadline falls back to the package defaults, so the configured
// behavior is a superset of the hardcoded one.
func DecisionAskSpecWithDefaults(recipient, sourceScenario, eventType, eventID string, raw json.RawMessage, now time.Time, sensitivityLabel string, defaultDeadline time.Duration) (hub.AskSpec, error) {
	if strings.TrimSpace(sensitivityLabel) == "" {
		sensitivityLabel = decisionSensitivityLabel
	}
	if defaultDeadline <= 0 {
		defaultDeadline = decisionDefaultDeadline
	}
	var facts decisionFacts
	if err := json.Unmarshal(raw, &facts); err != nil {
		return hub.AskSpec{}, fmt.Errorf("%w: decision payload is not valid JSON", hub.ErrInvalidArgument)
	}
	question := strings.TrimSpace(facts.Question)
	if question == "" || len(question) > maxDecisionQuestionLength {
		return hub.AskSpec{}, fmt.Errorf("%w: question is required and at most %d characters", hub.ErrInvalidArgument, maxDecisionQuestionLength)
	}
	if len(facts.Options) < 2 {
		return hub.AskSpec{}, fmt.Errorf("%w: a decision needs at least two options", hub.ErrInvalidArgument)
	}
	if len(facts.RecommendationReason) > maxDecisionRecommendationLen {
		return hub.AskSpec{}, fmt.Errorf("%w: recommendation_reason exceeds %d characters", hub.ErrInvalidArgument, maxDecisionRecommendationLen)
	}
	deadline := now.Add(defaultDeadline)
	deadlineSpecified := strings.TrimSpace(facts.Deadline) != ""
	if facts.RetainDefault && (strings.TrimSpace(facts.SubjectKey) == "" || deadlineSpecified || strings.TrimSpace(facts.DefaultAnswer) != "" || facts.Reversible) {
		return hub.AskSpec{}, fmt.Errorf("%w: retain_default requires a subject_key and no new default or deadline", hub.ErrInvalidArgument)
	}
	if value := strings.TrimSpace(facts.Deadline); value != "" {
		parsed, err := time.Parse(time.RFC3339, value)
		if err != nil {
			return hub.AskSpec{}, fmt.Errorf("%w: deadline must be RFC 3339", hub.ErrInvalidArgument)
		}
		deadline = parsed
	}
	if facts.ReassertWithinSeconds < 0 || facts.ReassertWithinSeconds > 1<<31 {
		return hub.AskSpec{}, fmt.Errorf("%w: reassert_within_seconds is out of range", hub.ErrInvalidArgument)
	}
	var assertedAt time.Time
	if value := strings.TrimSpace(facts.AssertedAt); value != "" {
		parsed, err := time.Parse(time.RFC3339Nano, value)
		if err != nil {
			return hub.AskSpec{}, fmt.Errorf("%w: asserted_at must be RFC 3339", hub.ErrInvalidArgument)
		}
		assertedAt = parsed
	}
	technicalDetails := facts.TechnicalDetails
	if strings.TrimSpace(technicalDetails) == "" {
		technicalDetails = facts.Note
	}
	templateName := strings.TrimSpace(facts.TemplateName)
	explainerHTML := facts.ExplainerHTML
	if templateName != "" {
		var renderErr error
		explainerHTML, renderErr = hub.RenderKitTemplate(templateName, facts.TemplateData)
		if renderErr != nil {
			return hub.AskSpec{}, fmt.Errorf("%w: decision template could not be rendered: %v", hub.ErrInvalidArgument, renderErr)
		}
	} else if facts.TemplateData != nil {
		return hub.AskSpec{}, fmt.Errorf("%w: template_data requires template_name", hub.ErrInvalidArgument)
	}
	subject := strings.TrimSpace(facts.Subject)
	if len(subject) > maxDecisionSubjectLength {
		subject = subject[:maxDecisionSubjectLength]
	}
	title := "Decision needed"
	if subject != "" {
		title += ": " + subject
	}
	return hub.AskSpec{
		Recipient:              recipient,
		Title:                  title,
		Question:               question,
		Options:                facts.Options,
		Recommended:            strings.TrimSpace(facts.Recommended),
		RecommendationReason:   strings.TrimSpace(facts.RecommendationReason),
		DefaultAnswer:          strings.TrimSpace(facts.DefaultAnswer),
		RetainDefault:          facts.RetainDefault,
		Reversible:             facts.Reversible,
		Urgency:                facts.Urgency,
		ContextURL:             eventContextURL(sourceScenario, eventType, facts.ContextURL),
		BigPicture:             facts.BigPicture,
		TechnicalDetails:       technicalDetails,
		Deadline:               deadline,
		DeadlineSpecified:      deadlineSpecified,
		SensitivityLabel:       sensitivityLabel,
		IdempotencyKey:         eventID,
		Source:                 sourceScenario,
		SourceEventType:        eventType,
		Correlation:            facts.Correlation,
		SubjectKey:             strings.TrimSpace(facts.SubjectKey),
		DecisionFamily:         strings.TrimSpace(facts.DecisionFamily),
		DecisionCause:          strings.TrimSpace(facts.DecisionCause),
		DecisionKind:           strings.TrimSpace(facts.DecisionKind),
		ReassertWithin:         time.Duration(facts.ReassertWithinSeconds) * time.Second,
		AssertedAt:             assertedAt,
		AcceptsContextRequests: facts.AcceptsContextRequests,
		ExplainerHTML:          explainerHTML,
		TemplateName:           templateName,
		TemplateData:           facts.TemplateData,
		Packet:                 facts.Packet,
		Questions:              facts.Questions,
		AnswerWindow:           facts.AnswerWindow,
	}, nil
}
