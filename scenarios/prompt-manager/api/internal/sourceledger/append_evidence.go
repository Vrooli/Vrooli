package sourceledger

import (
	"fmt"
	"mime"
	"net/http"

	"connectrpc.com/connect"
)

type appendWireKey struct{}

type appendWireEvidence struct {
	status int
	media  string
	owner  string
}

type appendWireObserver struct{ connect.HTTPClient }

func (o appendWireObserver) Do(request *http.Request) (*http.Response, error) {
	response, err := o.HTTPClient.Do(request)
	evidence, _ := request.Context().Value(appendWireKey{}).(*appendWireEvidence)
	if evidence == nil || response == nil {
		return response, err
	}
	evidence.status = response.StatusCode
	media, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	switch media {
	case "application/proto", "application/json", "text/plain", "text/html":
		evidence.media = media
	default:
		evidence.media = "unclassified"
	}
	switch response.Header.Get("X-Vrooli-Ledger-Ingress") {
	case "source-ledger":
		evidence.owner = "marked"
	case "":
		evidence.owner = "unmarked"
	default:
		evidence.owner = "unexpected-marker"
	}
	return response, err
}

type appendError struct {
	ingress   string
	wire      appendWireEvidence
	code      connect.Code
	missingID bool
	cause     error
}

func (e *appendError) Error() string {
	reason := ""
	if e.missingID {
		reason = ": no entry ID in acknowledgement"
	}
	if e.wire.status == 0 {
		return fmt.Sprintf("append source-ledger entry: ingress=%s response=absent connect=%s%s", e.ingress, e.code, reason)
	}
	return fmt.Sprintf("append source-ledger entry: ingress=%s http=%d media=%s owner=%s connect=%s%s",
		e.ingress, e.wire.status, e.wire.media, e.wire.owner, e.code, reason)
}

func (e *appendError) Unwrap() error { return e.cause }
