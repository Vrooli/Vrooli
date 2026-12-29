package config

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// AccessGuard decides which addresses may be on the tunnel. The access domain
// implements it.
type AccessGuard interface {
	// Closed are the addresses taken off because they were open to everyone,
	// each with the reason.
	Closed(ctx context.Context) (map[string]string, error)
	// Refuse returns those of the addresses for which it isn't proven that
	// they ask for the sign-in, each with the reason. Their DNS records exist
	// by then.
	Refuse(ctx context.Context, hosts []string, allowPublic bool) (map[string]string, error)
	// Changed says that the tunnel was changed. It doesn't wait.
	Changed()
}

// Guarded is the config service seen from the access domain: it takes the
// guard, and switches one address on or off.
type Guarded interface {
	// SetAccessGuard hands over the guard. The two domains need each other, so
	// it comes after construction and before anything is served.
	SetAccessGuard(guard AccessGuard)
	// Serve puts one address of the manifest on the tunnel or takes it off. It
	// leaves the route, its DNS record and the ownership ledger alone.
	Serve(ctx context.Context, host string, on bool) error
}

var _ Guarded = (*service)(nil)

func (s *service) SetAccessGuard(guard AccessGuard) { s.guard = guard }

func (s *service) Serve(ctx context.Context, host string, on bool) error {
	s.tunnel.Lock()
	defer s.tunnel.Unlock()
	return s.serve(ctx, host, on)
}

// serve needs the tunnel's lock.
func (s *service) serve(ctx context.Context, host string, on bool) error {
	cfg, err := s.deps.Repo.Get(ctx)
	if err != nil {
		return fmt.Errorf("read config: %w", err)
	}
	cfg.Mode = s.effectiveMode(ctx, cfg)
	live, err := s.liveIngress(ctx, cfg.Mode)
	if err != nil {
		return err
	}
	isLive := false
	for _, r := range live {
		isLive = isLive || strings.EqualFold(r.Hostname, host)
	}
	if isLive == on {
		return nil
	}
	if !on {
		return s.writeIngress(ctx, cfg, mergeIngress(nil, live, nil, map[string]bool{host: true}))
	}
	wanted, err := s.desiredEntries(ctx)
	if err != nil {
		return err
	}
	for _, d := range wanted {
		if strings.EqualFold(d.Hostname, host) {
			return s.writeIngress(ctx, cfg, mergeIngress([]DesiredEntry{d}, live, nil, nil))
		}
	}
	return errors.New("it has no route that is switched on")
}

// refuse says which of the addresses that a sync would put on the tunnel must
// stay off it. A new address gets its DNS record first: the sign-in stands
// before the tunnel, so it can be seen there while nothing is served yet.
func (s *service) refuse(ctx context.Context, cfg TunnelConfig, wanted []DesiredEntry, hosts []string, dryRun, allowPublic bool) (map[string]string, error) {
	refused := map[string]string{}
	if s.guard == nil || len(hosts) == 0 {
		return refused, nil
	}
	closed, err := s.guard.Closed(ctx)
	if err != nil {
		return nil, fmt.Errorf("read which addresses are closed: %w", err)
	}
	var fresh []string
	for _, host := range hosts {
		if why, is := closed[host]; is {
			refused[host] = why
			continue
		}
		fresh = append(fresh, host)
	}
	if dryRun || len(fresh) == 0 {
		return refused, nil
	}
	if cfg.Mode != ModeLocal {
		if err := s.reconcileDNS(ctx, only(wanted, fresh), nil, nil); err != nil {
			return nil, err
		}
	}
	more, err := s.guard.Refuse(ctx, fresh, allowPublic)
	if err != nil {
		return nil, fmt.Errorf("check that new addresses ask for the sign-in: %w", err)
	}
	for host, why := range more {
		refused[host] = why
	}
	return refused, nil
}

// confirm looks once more at what was just put on the tunnel, and takes off
// what doesn't ask for the sign-in after all.
func (s *service) confirm(ctx context.Context, hosts []string, refused map[string]string, allowPublic bool) error {
	if s.guard == nil || len(hosts) == 0 {
		return nil
	}
	late, err := s.guard.Refuse(ctx, hosts, allowPublic)
	if err != nil {
		late = make(map[string]string, len(hosts))
		for _, host := range hosts {
			late[host] = "It couldn't be checked after it was put on the tunnel."
		}
	}
	for _, host := range sortedKeys(late) {
		refused[host] = late[host]
		err = errors.Join(err, s.serve(context.WithoutCancel(ctx), host, false))
	}
	return err
}

// missing are the wanted addresses that the tunnel doesn't serve.
func missing(wanted []DesiredEntry, live []IngressRule) []string {
	served := map[string]bool{}
	for _, r := range live {
		served[r.Hostname] = true
	}
	var out []string
	for _, d := range wanted {
		if !served[d.Hostname] {
			out = append(out, d.Hostname)
		}
	}
	return out
}

func only(entries []DesiredEntry, hosts []string) []DesiredEntry {
	keep := make(map[string]bool, len(hosts))
	for _, h := range hosts {
		keep[h] = true
	}
	var out []DesiredEntry
	for _, d := range entries {
		if keep[d.Hostname] {
			out = append(out, d)
		}
	}
	return out
}

func except(entries []DesiredEntry, refused map[string]string) []DesiredEntry {
	var out []DesiredEntry
	for _, d := range entries {
		if _, is := refused[d.Hostname]; !is {
			out = append(out, d)
		}
	}
	return out
}

func exceptHosts(hosts []string, refused map[string]string) []string {
	var out []string
	for _, h := range hosts {
		if _, is := refused[h]; !is {
			out = append(out, h)
		}
	}
	return out
}

func sortedKeys(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func refusedMessage(refused map[string]string) string {
	if len(refused) == 0 {
		return ""
	}
	parts := make([]string, 0, len(refused))
	for _, host := range sortedKeys(refused) {
		parts = append(parts, host+": "+refused[host])
	}
	return fmt.Sprintf(" Not published, because it isn't proven that they ask for the sign-in: %s", strings.Join(parts, " "))
}
