package folders

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	blockHashHeader = "X-Folder-Block-Sha256"
	// slowBlock is how long one block may take on a poor connection.
	slowBlock = 5 * time.Minute
	maxNote   = 1 << 20
	lanes     = 6
	askFor    = 64
)

// Offer is how a sender opens a push. Signature covers the description's
// digest and the transfer id, by the computer whose files they are. It stays
// with the files wherever they wait, so the last receiver can still check who
// they came from.
type Offer struct {
	Description Description `json:"description"`
	Signature   []byte      `json:"signature"`
	LeftOut     LeftOutList `json:"left_out"`
}

// SignedPayload is what an Offer's signature covers.
func SignedPayload(id string, d Description) []byte {
	return []byte("vrooli-folder-offer-v1\n" + id + "\n" + d.Digest())
}

// Progress is a receiver's answer.
type Progress struct {
	Stage Stage   `json:"stage"`
	Done  int64   `json:"done"`
	Part  Part    `json:"part,omitempty"`
	Want  []int64 `json:"want,omitempty"`
}

type ReportState string

const (
	// ReportMoving carries progress.
	ReportMoving ReportState = "moving"
	// ReportPlaced means the folder was read back and is at Path.
	ReportPlaced ReportState = "placed"
	// ReportRefused means this side cannot do its part. Refusal says why.
	ReportRefused ReportState = "refused"
	// ReportArmed answers an order for later. Standby says how it stands.
	ReportArmed ReportState = "armed"
	// ReportHeld means this side keeps another computer's folder until it is
	// fetched. Offer proves whose it is.
	ReportHeld ReportState = "held"
	// ReportForgotten means nothing of the transfer is left on this side.
	ReportForgotten ReportState = "forgotten"
	// ReportRemoved means the folder this transfer made is not there any more.
	ReportRemoved ReportState = "removed"
)

// Report is what the computer doing the work says about a transfer.
type Report struct {
	State    ReportState `json:"state"`
	Done     int64       `json:"done,omitempty"`
	Path     string      `json:"path,omitempty"`
	Refusal  *Refusal    `json:"refusal,omitempty"`
	LeftOut  LeftOutList `json:"left_out"`
	Standby  *Standby    `json:"standby,omitempty"`
	Offer    *Offer      `json:"offer,omitempty"`
	Settings int64       `json:"settings,omitempty"`
	// Size is how large the folder is now, in an armed report by the side that
	// has it. Nil means that it was not measured.
	Size *int64 `json:"size,omitempty"`
}

// Standby is one side's view of the link used when the main computer is away.
type Standby struct {
	// Port is where this side listens, when it does.
	Port      int      `json:"port,omitempty"`
	Addresses []string `json:"addresses,omitempty"`
	Reaches   bool     `json:"reaches"`
	Room      *Room    `json:"room,omitempty"`
}

// Desk answers for one side of a transfer. The caller is already
// authenticated. Each method must check that the transfer is the caller's.
type Desk interface {
	Source(ctx context.Context, caller, id string) (*Source, error)
	// Offered describes a folder the caller may collect.
	Offered(ctx context.Context, caller, id string) (Offer, error)
	Open(ctx context.Context, caller, id string, offer Offer) (Progress, error)
	Receiver(ctx context.Context, caller, id string) (*Receiver, error)
	// Progress says how far a push has come. It must not say StagePlaced before
	// this side has recorded that it has the folder: the sender may be deleted
	// on the strength of it.
	Progress(ctx context.Context, caller, id string) (Progress, error)
	Finish(ctx context.Context, caller, id string) (Progress, error)
	Report(ctx context.Context, caller, id string, report Report) error
}

// Handler serves a Desk beneath prefix. identify authenticates a request and
// returns who is calling.
//
//	GET  {prefix}{id}/{part}/{block}
//	PUT  {prefix}{id}/{part}/{block}
//	POST {prefix}{id}/offer | finish | report
//	GET  {prefix}{id}/progress | offer
//	GET  {prefix}hello
func Handler(prefix string, desk Desk, identify func(*http.Request) (string, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		caller, err := identify(r)
		if err != nil || caller == "" {
			http.Error(w, "not recognised", http.StatusUnauthorized)
			return
		}
		control := http.NewResponseController(w)
		_ = control.SetReadDeadline(time.Now().Add(slowBlock))
		rest := strings.Split(strings.TrimPrefix(r.URL.Path, prefix), "/")
		ctx := r.Context()
		switch {
		case len(rest) == 1 && rest[0] == "hello" && r.Method == http.MethodGet:
			w.WriteHeader(http.StatusNoContent)
		case len(rest) == 3 && r.Method == http.MethodGet:
			serveBlock(w, r, desk, caller, rest)
		case len(rest) == 3 && r.Method == http.MethodPut:
			takeBlock(w, r, desk, caller, rest)
		case len(rest) == 2 && rest[1] == "progress" && r.Method == http.MethodGet:
			progress, err := desk.Progress(ctx, caller, rest[0])
			answer(w, progress, err)
		case len(rest) == 2 && rest[1] == "offer" && r.Method == http.MethodGet:
			offer, err := desk.Offered(ctx, caller, rest[0])
			answer(w, offer, err)
		case len(rest) == 2 && rest[1] == "offer" && r.Method == http.MethodPost:
			var offer Offer
			if err := readNote(r, &offer); err != nil {
				answer(w, nil, err)
				return
			}
			progress, err := desk.Open(ctx, caller, rest[0], offer)
			answer(w, progress, err)
		case len(rest) == 2 && rest[1] == "finish" && r.Method == http.MethodPost:
			progress, err := desk.Finish(ctx, caller, rest[0])
			answer(w, progress, err)
		case len(rest) == 2 && rest[1] == "report" && r.Method == http.MethodPost:
			var report Report
			if err := readNote(r, &report); err != nil {
				answer(w, nil, err)
				return
			}
			answer(w, struct{}{}, desk.Report(ctx, caller, rest[0], report))
		default:
			http.NotFound(w, r)
		}
	})
}

func serveBlock(w http.ResponseWriter, r *http.Request, desk Desk, caller string, rest []string) {
	block, err := strconv.ParseInt(rest[2], 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	source, err := desk.Source(r.Context(), caller, rest[0])
	var data []byte
	if err == nil {
		data, err = source.Read(Part(rest[1]), block)
	}
	if err != nil {
		answer(w, nil, err)
		return
	}
	sum := sha256.Sum256(data)
	w.Header().Set(blockHashHeader, hex.EncodeToString(sum[:]))
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	_, _ = w.Write(data)
}

func takeBlock(w http.ResponseWriter, r *http.Request, desk Desk, caller string, rest []string) {
	block, err := strconv.ParseInt(rest[2], 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	// The transfer is looked up before its body is read, so an unknown caller
	// costs no memory.
	receiver, err := desk.Receiver(r.Context(), caller, rest[0])
	if err != nil {
		answer(w, nil, err)
		return
	}
	data, err := readBlockBody(r.Body, r.ContentLength, r.Header.Get(blockHashHeader))
	if err == nil {
		err = receiver.Put(Part(rest[1]), block, data)
	}
	answer(w, struct{}{}, err)
}

func readBlockBody(body io.Reader, length int64, want string) ([]byte, error) {
	if length > PieceSize {
		return nil, refuse(ReasonBadDescriptor, "a block is larger than allowed")
	}
	data := make([]byte, 0, max(length, 0)+1)
	buffer := bytes.NewBuffer(data)
	if _, err := io.Copy(buffer, io.LimitReader(body, PieceSize+1)); err != nil {
		return nil, err
	}
	if buffer.Len() > PieceSize {
		return nil, refuse(ReasonBadDescriptor, "a block is larger than allowed")
	}
	if sum := sha256.Sum256(buffer.Bytes()); hex.EncodeToString(sum[:]) != want {
		return nil, refuse(ReasonCorrupt, "a block was damaged on the way")
	}
	return buffer.Bytes(), nil
}

func readNote(r *http.Request, into any) error {
	if err := json.NewDecoder(io.LimitReader(r.Body, maxNote)).Decode(into); err != nil {
		return refuse(ReasonBadDescriptor, "the request could not be read")
	}
	return nil
}

func answer(w http.ResponseWriter, value any, err error) {
	status := http.StatusOK
	if err != nil {
		var refusal *Refusal
		if !errors.As(err, &refusal) {
			http.Error(w, "the other computer had a problem", http.StatusInternalServerError)
			return
		}
		status, value = http.StatusConflict, refusal
	}
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

// Client speaks to a Desk on another computer.
type Client struct {
	// Base is the other side's address and the Handler's prefix.
	Base string
	HTTP *http.Client
	// Authorize adds the caller's proof to each request.
	Authorize func(*http.Request)
	// Reached is called after every answer, whatever it says.
	Reached func()
}

func (c *Client) do(ctx context.Context, method, path string, body []byte, headers map[string]string) (*http.Response, error) {
	request, err := http.NewRequestWithContext(ctx, method, c.Base+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	if c.Authorize != nil {
		c.Authorize(request)
	}
	response, err := c.HTTP.Do(request)
	if err != nil {
		return nil, err
	}
	if c.Reached != nil {
		c.Reached()
	}
	if response.StatusCode < 300 {
		return response, nil
	}
	defer response.Body.Close()
	text, _ := io.ReadAll(io.LimitReader(response.Body, 8<<10))
	if response.StatusCode == http.StatusConflict {
		var refusal Refusal
		if json.Unmarshal(text, &refusal) == nil && refusal.Reason != "" {
			return nil, &refusal
		}
	}
	return nil, fmt.Errorf("the other computer answered %s", response.Status)
}

func (c *Client) note(ctx context.Context, method, id, verb string, send, receive any) error {
	var body []byte
	if send != nil {
		var err error
		if body, err = json.Marshal(send); err != nil {
			return err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, slowBlock)
	defer cancel()
	response, err := c.do(ctx, method, url.PathEscape(id)+"/"+verb, body, map[string]string{"Content-Type": "application/json"})
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if receive == nil {
		return nil
	}
	return json.NewDecoder(io.LimitReader(response.Body, maxNote)).Decode(receive)
}

// Hello reports whether the other side can be reached and knows the caller.
func (c *Client) Hello(ctx context.Context) error {
	response, err := c.do(ctx, http.MethodGet, "hello", nil, nil)
	if err != nil {
		return err
	}
	return response.Body.Close()
}

func (c *Client) Report(ctx context.Context, id string, report Report) error {
	return c.note(ctx, http.MethodPost, id, "report", report, nil)
}

func (c *Client) offer(ctx context.Context, id string, offer Offer) (Progress, error) {
	var progress Progress
	return progress, c.note(ctx, http.MethodPost, id, "offer", offer, &progress)
}

// Offered asks what the other side has for the caller to collect.
func (c *Client) Offered(ctx context.Context, id string) (Offer, error) {
	var offer Offer
	return offer, c.note(ctx, http.MethodGet, id, "offer", nil, &offer)
}

func (c *Client) progress(ctx context.Context, id string) (Progress, error) {
	var progress Progress
	return progress, c.note(ctx, http.MethodGet, id, "progress", nil, &progress)
}

func (c *Client) finish(ctx context.Context, id string) (Progress, error) {
	var progress Progress
	return progress, c.note(ctx, http.MethodPost, id, "finish", nil, &progress)
}

func (c *Client) get(ctx context.Context, id string, part Part, block int64) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, slowBlock)
	defer cancel()
	response, err := c.do(ctx, http.MethodGet, blockPath(id, part, block), nil, nil)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	return readBlockBody(response.Body, response.ContentLength, response.Header.Get(blockHashHeader))
}

func (c *Client) put(ctx context.Context, id string, part Part, block int64, data []byte) error {
	ctx, cancel := context.WithTimeout(ctx, slowBlock)
	defer cancel()
	sum := sha256.Sum256(data)
	response, err := c.do(ctx, http.MethodPut, blockPath(id, part, block), data, map[string]string{
		"Content-Type": "application/octet-stream", blockHashHeader: hex.EncodeToString(sum[:]),
	})
	if err != nil {
		return err
	}
	return response.Body.Close()
}

func blockPath(id string, part Part, block int64) string {
	return url.PathEscape(id) + "/" + string(part) + "/" + strconv.FormatInt(block, 10)
}
