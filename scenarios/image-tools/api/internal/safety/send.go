package safety

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/draw"
	"maps"
	"math"
	"net/http"
	"slices"
	"strings"

	"github.com/disintegration/imaging"

	"image-tools/internal/access"
	"image-tools/internal/ops"
	"image-tools/internal/storage"
)

// SendRequest accepts a reference, never client-supplied pixels, model
// licences, decision ids, or a pre-computed consent decision.
type SendRequest struct {
	Use
	Ref       string `json:"ref"`
	LibraryID string `json:"library_id,omitempty"`
	Format    string `json:"format,omitempty"`
	Width     int    `json:"width,omitempty"`
	Height    int    `json:"height,omitempty"`
	Fit       string `json:"fit,omitempty"`
	Quality   int    `json:"quality,omitempty"`
}
type SendDecision struct {
	Answer
	Origin        Origin   `json:"origin"`
	Confirmations []string `json:"confirmations,omitempty"`
}

func (d *Decisions) Send(ctx context.Context, r SendRequest, checkOnly bool) (SendDecision, []byte, string, error) {
	var out SendDecision
	if access.Guest(ctx) {
		return out, nil, "", access.ErrPermissionDenied
	}
	if err := r.validate(); err != nil {
		return out, nil, "", err
	}
	raw, f, o, err := d.sendPicture(ctx, r, checkOnly)
	if err != nil {
		return out, nil, "", err
	}
	settings, err := d.Settings(ctx)
	if err != nil {
		return out, nil, "", err
	}
	facts := settings.facts(ctx, r.Use)
	maps.Copy(facts, Derive("kept", Part{"picture", f}))
	facts["act"], facts["step.likeness"] = "send", yes(o.Likeness)
	a, err := d.record(ctx, "send", "", facts, Decide(facts))
	if err != nil {
		return out, nil, "", err
	}
	out = SendDecision{Answer: a, Origin: o, Confirmations: sendConfirmations(a)}
	if checkOnly || a.Verdict != "allow" {
		return out, nil, "", nil
	}
	encoded, err := r.encode(raw, out)
	if err != nil {
		return out, nil, "", err
	}
	o.DecisionID = a.ID
	if err := d.remember(ctx, digest(encoded), facts, o); err != nil {
		return out, nil, "", err
	}
	return out, encoded, ops.MIMEFor(r.Format), nil
}

// Identify the owner's unanswered send questions from this exact decision.
// This is presentation data only. The send endpoint still checks every use.
func sendConfirmations(answer Answer) []string {
	if answer.Verdict != "ask" {
		return nil
	}
	var result []string
	for _, row := range policyRows.Rules {
		if row.Then != "ask" || !slices.ContainsFunc(answer.Because, func(reason Reason) bool { return reason.ID == row.ID }) {
			continue
		}
		for _, key := range []string{"terms", "likeness"} {
			if slices.Contains(row.When["ok."+key], "no") {
				result = addUnique(result, key)
			}
		}
	}
	return result
}

func (r SendRequest) encode(raw []byte, decision SendDecision) ([]byte, error) {
	encoded, err := render(raw, r)
	if err != nil {
		return nil, err
	}
	if slices.Contains(decision.Must, "mark") {
		return mark(encoded, r.Format, decision.Origin)
	}
	return encoded, nil
}

func (r *SendRequest) validate() error {
	if r.Format == "" {
		r.Format = "png"
	}
	if !sendFormat(r.Format) || !exportSize(r.Width, r.Height) ||
		!slices.Contains([]string{"", "contain", "cover"}, r.Fit) || r.Quality < 0 || r.Quality > 100 {
		return errors.New("choose a supported image format, size and quality")
	}
	return nil
}

func sendFormat(name string) bool { return slices.Contains([]string{"png", "jpeg", "webp"}, name) }

// Also check the completed aspect ratio when only one dimension was supplied.
func exportSize(w, h int) bool {
	return min(w, h) >= 0 && max(w, h) <= 16384 && int64(w)*int64(h) <= 100000000
}

func (d *Decisions) sendPicture(ctx context.Context, r SendRequest, checkOnly bool) ([]byte, Facts, Origin, error) {
	key, library, err := d.sendSource(ctx, r)
	if err != nil {
		return nil, nil, Origin{}, err
	}
	raw, hash, err := d.sendBytes(ctx, key, library != nil, checkOnly)
	if err != nil {
		return nil, nil, Origin{}, err
	}
	f, o, err := d.picture(ctx, hash, library, raw)
	if err == nil && library == nil && o.DecisionID == "" {
		err = errors.New("this result is missing its origin. Open the original photo or make the step again")
	}
	return raw, f, o, err
}

func (d *Decisions) sendSource(ctx context.Context, r SendRequest) (string, Facts, error) {
	key := r.Ref
	var library Facts
	if strings.HasPrefix(key, "library:") && d.PhotoFacts != nil {
		id := strings.TrimPrefix(key, "library:")
		var err error
		key, library, err = d.PhotoFacts(ctx, access.Owner(ctx), id)
		if err != nil || library == nil || key == "" {
			return "", nil, errors.New("this photo is unavailable")
		}
	} else if !strings.HasPrefix(key, "out/") {
		return "", nil, errors.New("choose a photo or a retained result")
	}

	return key, library, nil
}

func (d *Decisions) sendBytes(ctx context.Context, key string, library, checkOnly bool) ([]byte, string, error) {
	// A preview can use a managed, immutable content key. An actual send
	// always rereads, hashes and checks the exact bytes it will encode.
	var raw []byte
	hash := ""
	if checkOnly {
		if library {
			hash = immutableDigest(key)
		} else if d.DB != nil {
			_ = d.DB.QueryRowContext(ctx, `SELECT digest FROM safety_releases WHERE owner_key=? AND blob_key=? AND decision_id!=''`, access.Owner(ctx), key).Scan(&hash)
		}
	}
	if hash == "" {
		var err error
		raw, err = d.read(ctx, key)
		if err != nil {
			return nil, "", errors.New("this file is unavailable")
		}
		hash = digest(raw)
	}

	return raw, hash, nil
}

func immutableDigest(key string) string {
	parts := strings.Split(key, "/")
	if len(parts) == 3 && parts[0] == "library" && validDigest(parts[2]) && parts[1] == parts[2][:2] {
		return parts[2]
	}
	return ""
}

func render(raw []byte, r SendRequest) ([]byte, error) {
	// Decode and encode from pixels so GPS, prompts, names, and unrelated
	// metadata are excluded even for a full-size send of an unedited photo.
	inspected, err := storage.DefaultGuard().Inspect(bytes.NewReader(raw))
	if err != nil {
		return nil, fmt.Errorf("inspect photo: %w", err)
	}
	var img image.Image
	if inspected.Format == ops.FormatJPEG {
		// A phone JPEG can store the rotation solely in EXIF. Match display
		// coordinates before cropping, resizing and dropping metadata.
		img, err = imaging.Decode(bytes.NewReader(raw), imaging.AutoOrientation(true))
	} else {
		img, _, err = ops.Decode(raw)
	}
	if err != nil {
		return nil, err
	}
	w, h := r.Width, r.Height
	if max(w, h) > 0 {
		if w == 0 {
			w = max(1, h*img.Bounds().Dx()/img.Bounds().Dy())
		}
		if h == 0 {
			h = max(1, w*img.Bounds().Dy()/img.Bounds().Dx())
		}
		if !exportSize(w, h) {
			return nil, errors.New("requested export is too large")
		}
		if r.Fit == "cover" {
			img = imaging.Fill(img, w, h, imaging.Center, imaging.Lanczos)
		} else {
			img = fitExport(img, w, h)
		}
	}
	if r.Format == ops.FormatJPEG {
		// JPEG has no alpha. Match the white paper in the export preview.
		if opaque, ok := img.(interface{ Opaque() bool }); !ok || !opaque.Opaque() {
			flat := image.NewRGBA(img.Bounds())
			draw.Draw(flat, flat.Bounds(), image.White, image.Point{}, draw.Src)
			draw.Draw(flat, flat.Bounds(), img, img.Bounds().Min, draw.Over)
			img = flat
		}
	}
	return ops.Encode(img, r.Format, ops.EncodeOptions{Quality: r.Quality})
}

func fitExport(img image.Image, w, h int) image.Image {
	sw, sh := img.Bounds().Dx(), img.Bounds().Dy()
	if sw <= w && sh <= h {
		return img
	}
	// The preview rounds the short edge to a whole pixel. Fitting the
	// rounded box a second time can cut pixels from the long edge.
	scale := float64(max(w, h)) / float64(max(sw, sh))
	if scale <= 1 && w == max(1, int(math.Round(float64(sw)*scale))) && h == max(1, int(math.Round(float64(sh)*scale))) {
		return imaging.Resize(img, w, h, imaging.Lanczos)
	}
	return imaging.Fit(img, w, h, imaging.Lanczos)
}

const markName = "Tarazed AI"

// ImportMark holds the one piece of evidence a file can contribute after
// decoding. A restore can discard the full image before reading its facts.
type ImportMark struct{ present bool }

func ReadImportMark(raw []byte) ImportMark {
	return ImportMark{present: bytes.Contains(raw, []byte(markName+"\x00"))}
}

// ImportFacts preserves stronger local restrictions on a content match.
func ImportFacts(raw []byte, facts map[string]string) map[string]string {
	mark := ReadImportMark(raw)
	if !mark.present {
		return facts
	}
	if facts == nil {
		facts = taken()
	} else {
		facts = maps.Clone(facts)
	}
	mark.Apply(facts)
	return facts
}

// Apply can only add limits to the caller's own copy of the facts.
func (mark ImportMark) Apply(f Facts) {
	if !mark.present || f["picture.made"] == "made" || f["picture.made"] == "changed" {
		return
	}
	f["picture.made"] = "changed"
	for _, key := range []string{"model.sell", "model.host"} {
		if f[key] == "yes" {
			f[key] = "ask"
		}
	}
}

// Only manifest step ids and hashes leave this installation. This marker
// describes edits. A recipient can remove it, so it is never proof of origin.
func (o Origin) marker() ([]byte, error) {
	payload, err := json.Marshal(struct {
		AI      bool     `json:"ai"`
		Steps   []string `json:"steps"`
		Parents []string `json:"parents"`
	}{true, o.Steps, o.Parents})
	if err != nil {
		return nil, err
	}
	content := append([]byte(markName+"\x00"), payload...)
	if len(content) > 65533 {
		return nil, errors.New("origin is too large to embed")
	}
	return content, nil
}

func mark(raw []byte, format string, o Origin) ([]byte, error) {
	content, err := o.marker()
	if err != nil {
		return nil, err
	}
	switch format {
	case "png":
		if len(raw) < 33 || detectMediaType(raw) != "image/png" {
			break
		}
		chunk := binary.BigEndian.AppendUint32(nil, uint32(len(content)))
		chunk = append(chunk, "tEXt"...)
		chunk = append(chunk, content...)
		chunk = binary.BigEndian.AppendUint32(chunk, crc32.ChecksumIEEE(chunk[4:]))
		return slices.Insert(raw, 33, chunk...), nil
	case "jpeg":
		if !bytes.HasPrefix(raw, []byte{0xff, 0xd8}) {
			break
		}
		chunk := binary.BigEndian.AppendUint16([]byte{255, 254}, uint16(len(content)+2))
		return slices.Insert(raw, 2, append(chunk, content...)...), nil
	case "webp":
		if !webP(raw) {
			break
		}
		raw = append(raw, "TRZD"...)
		raw = binary.LittleEndian.AppendUint32(raw, uint32(len(content)))
		raw = append(raw, content...)
		if len(raw)%2 != 0 {
			raw = append(raw, 0)
		}
		binary.LittleEndian.PutUint32(raw[4:8], uint32(len(raw)-8))
		return raw, nil
	}
	return nil, errors.New("cannot embed the AI mark in this file")
}

// Mark the image in the durable result too. A caller using a job's original
// blob URL gets the same provenance as the Send out sheet. The media bytes
// were already reviewed, so this changes only container metadata.
func (d *Decisions) publishMark(ctx context.Context, key string, raw []byte, f Facts, o Origin) ([]byte, error) {
	send := maps.Clone(f)
	send["act"], send["stage"] = "send", "kept"
	if !slices.Contains(Decide(send).Must, "mark") {
		return raw, nil
	}
	mime := http.DetectContentType(raw)
	format := strings.TrimPrefix(mime, "image/")
	if !sendFormat(format) {
		return raw, nil
	}
	if format == "png" {
		clean, err := cleanPNG(raw)
		if err != nil {
			return nil, err
		}
		raw = clean
	}
	encoded, err := mark(raw, format, o)
	if err != nil {
		return nil, err
	}
	hash := digest(encoded)
	if err := d.remember(ctx, hash, f, o); err != nil {
		return nil, err
	}
	if key != "" {
		if err := d.Blobs.Put(ctx, key, bytes.NewReader(encoded), mime); err != nil {
			return nil, err
		}
	}
	return encoded, nil
}

// Remove text, embedded location and data appended beyond IEND without
// recompressing a provider's PNG or changing its colour or transparency.
func cleanPNG(raw []byte) ([]byte, error) {
	out := append([]byte{}, raw[:8]...)
	for i := 8; i <= len(raw)-12; {
		end := i + 12 + int(binary.BigEndian.Uint32(raw[i:i+4]))
		if end < i+12 || end > len(raw) {
			break
		}
		kind := string(raw[i+4 : i+8])
		switch kind {
		case "tEXt", "iTXt", "zTXt", "eXIf":
		default:
			out = append(out, raw[i:end]...)
		}
		if kind == "IEND" {
			return out, nil
		}
		i = end
	}
	return nil, errors.New("incomplete PNG")
}
