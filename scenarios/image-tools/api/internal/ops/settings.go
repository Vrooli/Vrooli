package ops

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	opsv1 "github.com/vrooli/vrooli/packages/proto/gen/go/image-tools/v1/ops"
	"google.golang.org/protobuf/encoding/protojson"
	"image-tools/internal/capability"
)

// ParseSettings accepts a flat step or an existing OpParams JSON envelope.
// Only the selected tool's keys are writable. Multipart bytes and the settings
// of unrelated tools never come from a caller's JSON.
func ParseSettings(operation string, raw []byte) (*Settings, error) {
	m, ok := capability.Get(operation)
	if !ok || m.Engine != capability.EngineCompute {
		return nil, fmt.Errorf("unknown pixel operation %q", operation)
	}
	var p Settings
	if len(raw) == 0 {
		return &p, nil
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil || fields == nil {
		return nil, fmt.Errorf("invalid params: expected a settings object")
	}
	if raw, ok := fields["knockout"]; ok {
		var k opsv1.Knockout
		if err := protojson.Unmarshal(raw, &k); err != nil {
			return nil, fmt.Errorf("invalid knockout: %w", err)
		}
		p.KnockoutX, p.KnockoutY = k.GetX(), k.GetY()
		p.KnockoutWidth, p.KnockoutHeight = k.GetWidth(), k.GetHeight()
		p.KnockoutFeather, p.KnockoutSolid = k.GetFeather(), k.GetSolid()
		delete(fields, "knockout")
	}
	for key, wrapper := range fields {
		if snake(key) != operation || !bytes.HasPrefix(bytes.TrimSpace(wrapper), []byte("{")) {
			continue
		}
		if len(fields) != 1 {
			return nil, fmt.Errorf("invalid params: expected only %q", operation)
		}
		fields = nil
		if err := json.Unmarshal(wrapper, &fields); err != nil {
			return nil, fmt.Errorf("invalid params: %w", err)
		}
		break
	}
	if m.Layered {
		body, err := json.Marshal(map[string]any{operation: fields})
		if err != nil {
			return nil, err
		}
		var pb opsv1.OpParams
		if err := protojson.Unmarshal(body, &pb); err != nil {
			return nil, fmt.Errorf("invalid params: %w", err)
		}
		if err := layers(&pb, &p); err != nil {
			return nil, err
		}
		return &p, nil
	}
	normal := make(map[string]json.RawMessage, len(fields))
	for key, value := range fields {
		id := snake(key)
		var wire string
		for _, s := range m.Settings {
			if s.ID == id {
				wire = s.Wire
				break
			}
		}
		if wire == "" || normal[id] != nil {
			return nil, fmt.Errorf("invalid params: unknown or repeated field %q on %s", key, operation)
		}
		if wire == "Int64" || wire == "Int32" {
			bits := 64
			if wire == "Int32" {
				bits = 32
			}
			n, err := strconv.ParseInt(strings.Trim(string(value), "\""), 10, bits)
			if err != nil {
				return nil, fmt.Errorf("invalid params: %s must be a signed %d-bit integer", key, bits)
			}
			value = []byte(strconv.FormatInt(n, 10))
		}
		normal[id] = value
	}
	data, err := json.Marshal(normal)
	if err != nil {
		return nil, err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(&p); err != nil {
		return nil, fmt.Errorf("invalid params: %w", err)
	}
	return &p, nil
}

func snake(s string) string {
	var b strings.Builder
	for _, c := range s {
		if c >= 'A' && c <= 'Z' {
			b.WriteByte('_')
			c += 'a' - 'A'
		}
		b.WriteRune(c)
	}
	return b.String()
}

func FromProto(operation string, pb *opsv1.OpParams) (*Settings, error) {
	data, err := protojson.MarshalOptions{UseProtoNames: true}.Marshal(pb)
	if err != nil {
		return nil, err
	}
	return ParseSettings(operation, data)
}

func layers(pb *opsv1.OpParams, p *Settings) error {
	scene := pb.GetComposite()
	if q := pb.GetParallax(); q != nil {
		scene = q.GetScene()
		if q.GetStartCamera() == nil || q.GetEndCamera() == nil {
			return fmt.Errorf("parallax start_camera and end_camera are required")
		}
		p.Parallax = &ParallaxSequence{
			Start:  layeredCamera(q.GetStartCamera()),
			End:    layeredCamera(q.GetEndCamera()),
			Frames: q.GetFrames(),
			FPS:    q.GetFramesPerSecond(),
		}
	}
	if scene != nil {
		p.Width, p.Height, p.Background = int(scene.GetWidth()), int(scene.GetHeight()), scene.GetBackground()
		if c := scene.GetCamera(); c != nil {
			camera := layeredCamera(c)
			p.Camera = &camera
		}
		for _, plate := range scene.GetPlates() {
			p.Plates = append(p.Plates, PlateSpec{
				Name: plate.GetName(), Depth: int(plate.GetDepth()), Blend: plate.GetBlend(),
				Opacity: plate.GetOpacity(), Distance: plate.Distance,
			})
		}
	}
	return nil
}

func layeredCamera(c *opsv1.LayeredCamera) LayeredCamera {
	return LayeredCamera{
		X: c.GetX(), Y: c.GetY(), Z: c.GetZ(),
		YawDegrees: c.GetYawDegrees(), PitchDegrees: c.GetPitchDegrees(),
		FocalLengthPixels: c.GetFocalLengthPixels(), RequireOpaque: c.GetRequireOpaque(),
	}
}
