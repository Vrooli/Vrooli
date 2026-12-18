package handlers

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"image/jpeg"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/driver"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/automation/session"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/domain"
	"github.com/vrooli/vrooli/scenarios/device-control/api/browser/performance"
)

var frameInputSource = regexp.MustCompile(`^[0-9a-f]{32}$`)

const (
	maxFrameHeaderBytes = 16 * 1024
	maxViewportSide     = 16_384
)

// frameViewport describes CSS input coordinates. JPEG dimensions can differ.
type frameViewport struct {
	ViewportWidth  *int `json:"viewport_width,omitempty"`
	ViewportHeight *int `json:"viewport_height,omitempty"`
}

func (v frameViewport) valid() bool {
	if v.ViewportWidth == nil || v.ViewportHeight == nil {
		return v.ViewportWidth == nil && v.ViewportHeight == nil
	}
	return *v.ViewportWidth > 0 && *v.ViewportWidth <= maxViewportSide &&
		*v.ViewportHeight > 0 && *v.ViewportHeight <= maxViewportSide
}

type driverFrame struct {
	packet []byte
	jpeg   []byte
	frameViewport
	Version    int                      `json:"version"`
	Source     *driver.FrameSource      `json:"source"`
	CapturedAt time.Time                `json:"captured_at"`
	Timing     *performance.FrameHeader `json:"timing,omitempty"`
}

// Source identity is mandatory and independent of optional timing telemetry.
func decodeDriverFrame(data []byte) (*driverFrame, error) {
	invalid := errors.New("invalid recording frame envelope")
	if len(data) < 4 {
		return nil, invalid
	}
	length := int(binary.BigEndian.Uint32(data[:4]))
	if length <= 0 || length > maxFrameHeaderBytes || length > len(data)-6 {
		return nil, invalid
	}
	var header driverFrame
	if err := json.Unmarshal(data[4:4+length], &header); err != nil {
		return nil, err
	}
	payload := data[4+length:]
	if header.Version != 1 || header.Source == nil || !header.frameViewport.valid() ||
		(header.Source.StreamKind != "recording" && header.Source.StreamKind != "execution") ||
		(header.Source.InputSource != "" && !frameInputSource.MatchString(header.Source.InputSource)) ||
		header.CapturedAt.IsZero() || payload[0] != 0xff || payload[1] != 0xd8 {
		return nil, invalid
	}
	header.packet, header.jpeg = data, payload
	return &header, nil
}

// Consult the current session on every admission, including after HTTP capture.
func (h *Handler) framePage(sessionID string, source *driver.FrameSource) (uuid.UUID, bool) {
	owner, ok := h.recordModeService.GetSession(sessionID)
	if !ok || owner == nil {
		return uuid.Nil, false
	}
	page, ok := framePageMetadata(owner, source)
	if !ok {
		return uuid.Nil, false
	}
	return page.PageID, true
}

type viewerPage struct {
	PageID    uuid.UUID `json:"page_id"`
	PageTitle string    `json:"page_title"`
	PageURL   string    `json:"page_url"`
}

func framePageMetadata(owner *session.Session, source *driver.FrameSource) (*viewerPage, bool) {
	pageID, accepted := owner.FramePage(source)
	if !accepted {
		return nil, false
	}
	page, ok := owner.Pages().GetPage(pageID)
	if !ok || page.Status != domain.PageStatusActive {
		return nil, false
	}
	return &viewerPage{pageID, page.Title, page.URL}, true
}

// A hybrid viewer sees the session only. Construct an allowlisted header
// and right-align it against the JPEG, without exposing the driver's prefix.
// The caller transfers the entire WebSocket message to one immutable packet.
func (f *driverFrame) viewerPacket(page *viewerPage) []byte {
	header, err := json.Marshal(struct {
		frameViewport
		*viewerPage
		Version     int       `json:"version"`
		SessionID   string    `json:"session_id"`
		InputSource string    `json:"input_source,omitempty"`
		CapturedAt  time.Time `json:"captured_at"`
	}{f.frameViewport, page, 1, f.Source.SessionID, f.Source.InputSource, f.CapturedAt})
	if err != nil {
		return nil
	}
	size := 4 + len(header) + len(f.jpeg)
	var packet []byte
	if size <= len(f.packet) {
		packet = f.packet[len(f.packet)-size : len(f.packet) : len(f.packet)]
	} else {
		packet = make([]byte, size)
		copy(packet[4+len(header):], f.jpeg)
	}
	binary.BigEndian.PutUint32(packet, uint32(len(header)))
	copy(packet[4:], header)
	return packet
}

func jpegDimensions(data []byte) (int, int) {
	config, err := jpeg.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return 0, 0
	}
	return config.Width, config.Height
}
