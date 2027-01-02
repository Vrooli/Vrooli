package driver

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"
)

const maxLiveJPEGBytes = 8 << 20
const maxLiveFrameHeaderBytes = 16 << 10

// OpenFrameStream keeps a managed capture attached to the owned driver lease.
func (c *Client) OpenFrameStream(ctx context.Context, sessionID, executionID, leaseID string) (io.ReadCloser, error) {
	if err := validateSessionOwner(executionID, leaseID); err != nil {
		return nil, err
	}
	path := "/session/" + url.PathEscape(sessionID) + "/record/frame-stream"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+path, nil)
	if err != nil {
		return nil, err
	}
	setSessionOwnerHeaders(req.Header, executionID, leaseID)
	client := c.httpClient
	if standard, ok := client.(*http.Client); ok {
		streaming := *standard
		streaming.Timeout = 0
		streaming.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
		client = &streaming
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "application/octet-stream" {
		resp.Body.Close()
		return nil, errors.New("managed browser capture did not open")
	}
	return resp.Body, nil
}

// LiveFrame contains a source-bearing JPEG and its verified CSS viewport.
// A heartbeat is represented by an empty frame.
type LiveFrame struct {
	Source     FrameSource
	Width      int
	Height     int
	JPEG       []byte
	PageURL    string
	CapturedAt time.Time
}

// LiveFrameReader reuses JPEG storage within one viewer stream.
// The returned JPEG is valid until the next Read call.
type LiveFrameReader struct {
	jpeg []byte
}

func (reader *LiveFrameReader) Read(r io.Reader) (LiveFrame, error) {
	invalid := errors.New("invalid managed browser driver frame")
	var length [4]byte
	if _, err := io.ReadFull(r, length[:]); err != nil {
		return LiveFrame{}, err
	}
	size := int(binary.BigEndian.Uint32(length[:]))
	if size == 0 {
		return LiveFrame{}, nil
	}
	if size < 7 || size > maxLiveJPEGBytes+maxLiveFrameHeaderBytes+4 {
		return LiveFrame{}, invalid
	}
	if _, err := io.ReadFull(r, length[:]); err != nil {
		return LiveFrame{}, err
	}
	headerSize := int(binary.BigEndian.Uint32(length[:]))
	if headerSize <= 0 || headerSize > maxLiveFrameHeaderBytes || headerSize > size-6 {
		return LiveFrame{}, invalid
	}
	headerBytes := make([]byte, headerSize)
	if _, err := io.ReadFull(r, headerBytes); err != nil {
		return LiveFrame{}, err
	}
	var header struct {
		Version    int         `json:"version"`
		Source     FrameSource `json:"source"`
		CapturedAt time.Time   `json:"captured_at"`
		Width      int         `json:"viewport_width"`
		Height     int         `json:"viewport_height"`
		PageURL    string      `json:"page_url"`
	}
	if err := json.Unmarshal(headerBytes, &header); err != nil || header.Version != 1 || header.CapturedAt.IsZero() {
		return LiveFrame{}, invalid
	}
	jpegSize := size - 4 - headerSize
	if jpegSize > maxLiveJPEGBytes {
		return LiveFrame{}, invalid
	}
	// Avoid retaining unusually large frames for the lifetime of a viewer.
	jpeg := reader.jpeg
	if cap(jpeg) < jpegSize {
		jpeg = make([]byte, jpegSize)
		if jpegSize <= 1<<20 {
			reader.jpeg = jpeg
		}
	}
	jpeg = jpeg[:jpegSize]
	if _, err := io.ReadFull(r, jpeg); err != nil {
		return LiveFrame{}, err
	}
	if jpeg[0] != 0xff || jpeg[1] != 0xd8 {
		return LiveFrame{}, invalid
	}
	return LiveFrame{
		Source: header.Source, Width: header.Width, Height: header.Height, JPEG: jpeg,
		PageURL: header.PageURL, CapturedAt: header.CapturedAt,
	}, nil
}
