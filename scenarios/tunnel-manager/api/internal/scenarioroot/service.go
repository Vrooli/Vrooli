package scenarioroot

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
)

// Service contains only the UI declaration used by Tunnel Manager. A zero
// port is never a forwarding target, even when the app has a valid range.
type Service struct {
	Name, Category string
	UIPort         uint16
	Ranged         bool
	HealthPath     string
}

// ErrInvalidManifest distinguishes malformed declarations from missing files.
var ErrInvalidManifest = errors.New("invalid service.json")

func (r *Resolver) Service(scenario string) (Service, error) {
	return r.ServiceContext(context.Background(), scenario)
}

func (r *Resolver) ServiceContext(ctx context.Context, scenario string) (Service, error) {
	if r != nil && r.desktop != nil {
		return r.desktopService(ctx, scenario)
	}
	root, err := r.open()
	if err != nil {
		return Service{}, err
	}
	defer root.Close()
	return r.readService(root, scenario)
}

func (r *Resolver) readService(root *os.Root, scenario string) (Service, error) {
	path, err := r.servicePath(scenario)
	if err != nil {
		return Service{}, err
	}
	data, err := root.ReadFile(path)
	if err != nil {
		return Service{}, err
	}
	var doc *struct {
		Service struct{ DisplayName, Category string }
		Ports   struct {
			UI struct {
				Port  uint16
				Range string
			}
		}
		Components struct {
			UI struct {
				Run struct{ Readiness struct{ Type, Path string } }
			}
		}
		Lifecycle struct {
			Health struct{ Endpoints struct{ UI string } }
		}
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return Service{}, fmt.Errorf("%w: %v", ErrInvalidManifest, err)
	}
	if doc == nil {
		return Service{}, fmt.Errorf("%w: expected an object", ErrInvalidManifest)
	}
	ui := doc.Ports.UI
	ranged := ui.Port == 0 && ui.Range != ""
	if ranged && !validPortRange(ui.Range) {
		return Service{}, fmt.Errorf("%w: invalid UI port range", ErrInvalidManifest)
	}
	name := cmp.Or(strings.TrimSpace(doc.Service.DisplayName), scenario)
	health := doc.Lifecycle.Health.Endpoints.UI
	ready := doc.Components.UI.Run.Readiness
	if ready.Type == "http" && ready.Path != "" {
		health = ready.Path
	}
	return Service{Name: name, Category: doc.Service.Category, UIPort: ui.Port, Ranged: ranged, HealthPath: health}, nil
}

// UIPort returns a fixed target only. Ranged apps must first be assigned a port.
func (r *Resolver) UIPort(ctx context.Context, scenario string) (int, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	svc, err := r.ServiceContext(ctx, scenario)
	if err != nil {
		return 0, err
	}
	if svc.UIPort == 0 {
		return 0, fmt.Errorf("scenario %q has no fixed UI port", scenario)
	}
	return int(svc.UIPort), nil
}

func (r *Resolver) IsScenario(ctx context.Context, scenario string) bool {
	if ctx.Err() != nil {
		return false
	}
	_, err := r.ServiceContext(ctx, scenario)
	return err == nil
}

func validPortRange(value string) bool {
	lo, hi, ok := strings.Cut(value, "-")
	if !ok {
		return false
	}
	first, err := strconv.ParseUint(lo, 10, 16)
	if err != nil || first == 0 {
		return false
	}
	last, err := strconv.ParseUint(hi, 10, 16)
	return err == nil && last >= first
}
