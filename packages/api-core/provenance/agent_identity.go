package provenance

import "strings"

// An agent is who it is across runs: what it rented and what it may spend hang
// on this identity, so every app that keeps either must read it from here.
//
// A launched agent is its launch profile. A session a person started themselves
// has none: its token carries the kind of harness in the profile's place, so it
// is "sessions:<kind>", which no launch profile may take.
const sessionsOf = "sessions:"

var harnessNames = map[string]string{"claude-code": "Claude Code", "codex": "Codex", "opencode": "OpenCode"}

// AgentProfile is the identity a verified token stands for, from its profile
// key and signed metadata. It is empty when the token names none.
func AgentProfile(profileKey string, meta map[string]string) string {
	profileKey = strings.TrimSpace(profileKey)
	// An attached session's own token says so. A session's permission token
	// names its authorization instead.
	if meta["execution_mode"] == "attached" || meta["authorization_id"] != "" {
		if profileKey == "" {
			return ""
		}
		return sessionsOf + profileKey
	}
	if strings.HasPrefix(profileKey, sessionsOf) {
		return ""
	}
	return profileKey
}

// AgentName is what a person calls the agent with this identity.
func AgentName(identity string) string {
	harness, session := strings.CutPrefix(identity, sessionsOf)
	if !session {
		return identity
	}
	if name, ok := harnessNames[harness]; ok {
		harness = name
	}
	return harness + " sessions you start in Web Console, signed in"
}
