// Package proxyresponse forwards bounded HTTP response bodies and reports
// upstream read failures through Web Console's canonical error contract.
package proxyresponse

import (
	"errors"
	"io"
	"net/http"

	"github.com/vrooli/api-core/apihttp"
	"web-console/internal/errorcontract"
)

const DefaultMaxBodyBytes int64 = 1 << 20

type sourceReader struct {
	io.Reader
	err error
}

type responseTooLarge struct{}

func (responseTooLarge) Error() string { return "upstream response exceeds the forwarding limit" }

func (r *sourceReader) Read(buffer []byte) (int, error) {
	n, err := r.Reader.Read(buffer)
	if err != nil && !errors.Is(err, io.EOF) {
		r.err = err
	}
	return n, err
}

// CopyBody forwards at most limit bytes. Source read and overflow failures are
// logged with catalog semantics; downstream write errors are left to the
// shared response observer because they commonly mean the client disconnected.
func CopyBody(w http.ResponseWriter, r *http.Request, response *http.Response, operation, errorCode string, limit int64) {
	body := &sourceReader{Reader: response.Body}
	logFailure := func(cause error) {
		errorcontract.LogFailure(w, nil, apihttp.APIFailure{
			Operation: operation, RequestID: r.Header.Get("X-Request-ID"), Code: errorCode,
			ResponseStatus: response.StatusCode, Cause: cause,
		})
	}
	written, copyErr := io.CopyN(w, body, limit)
	if body.err != nil {
		logFailure(body.err)
		return
	}
	if copyErr != nil || written < limit {
		return
	}
	tooLarge := response.ContentLength > limit
	if response.ContentLength < 0 {
		var probe [1]byte
		n, _ := body.Read(probe[:])
		if body.err != nil {
			logFailure(body.err)
			return
		}
		tooLarge = n > 0
	}
	if tooLarge {
		logFailure(responseTooLarge{})
	}
}
