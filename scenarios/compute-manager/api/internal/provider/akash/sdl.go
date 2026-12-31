package akash

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"compute-manager/internal/provider"
)

// renderSDL builds a single-service Akash SDL v2 manifest for one shape and
// returns it with its digest. The service runs an SSH server and exposes one
// global port, so Bridge can join the lease at the address the provider gives
// back. The manifest is deterministic: the same request always renders the
// same bytes, so its digest is the lease's workload identity.
func renderSDL(shape Shape, spec provider.Spec) (string, string, error) {
	image := strings.TrimSpace(spec.Image)
	if image == "" {
		image = DefaultImage
	}
	if !pinned(image) {
		return "", "", fmt.Errorf("Akash needs an image pinned to a tag, not %q", image)
	}
	service := "vrooli"
	var b strings.Builder
	fmt.Fprintf(&b, "version: \"2.0\"\n")
	fmt.Fprintf(&b, "services:\n  %s:\n    image: %s\n    expose:\n      - port: 22\n        as: 22\n        proto: tcp\n        to:\n          - global: true\n", service, strconv.Quote(image))
	if start := strings.TrimSpace(spec.UserData); start != "" {
		// The person's start command runs when the lease comes up. It is
		// carried in the manifest, not in a provider-specific field.
		fmt.Fprintf(&b, "    command:\n      - /bin/sh\n      - -c\n      - %s\n", strconv.Quote(start))
	}
	fmt.Fprintf(&b, "profiles:\n  compute:\n    %s:\n      resources:\n        cpu:\n          units: %s\n        memory:\n          size: %s\n        storage:\n          - size: %s\n", service, shape.CPUUnits, shape.Memory, shape.Storage)
	if shape.GPUs > 0 {
		fmt.Fprintf(&b, "        gpu:\n          units: %d\n          attributes:\n            vendor:\n              nvidia:\n                - model: %s\n                - ram: %s\n", shape.GPUs, shape.GPU, shape.GPUMemory)
	}
	fmt.Fprintf(&b, "  placement:\n    place:\n      pricing:\n        %s:\n          denom: %s\n          amount: 1\n", service, Denom)
	fmt.Fprintf(&b, "deployment:\n  %s:\n    place:\n      profile: compute\n      count: 1\n", service)
	sdl := b.String()
	sum := sha256.Sum256([]byte(sdl))
	return sdl, hex.EncodeToString(sum[:]), nil
}

// pinned refuses an image without an explicit tag or digest, because Akash
// cannot resolve a moving image.
func pinned(image string) bool {
	if image == "" || strings.ContainsAny(image, " \t\r\n'\"$`)") {
		return false
	}
	if i := strings.LastIndex(image, "@sha256:"); i >= 0 {
		digest := image[i+len("@sha256:"):]
		if i == 0 || len(digest) != 64 {
			return false
		}
		_, err := hex.DecodeString(digest)
		return err == nil
	}
	last := image[strings.LastIndex(image, "/")+1:]
	colon := strings.LastIndex(last, ":")
	if colon <= 0 || colon == len(last)-1 {
		return false
	}
	return !strings.EqualFold(last[colon+1:], "latest")
}
