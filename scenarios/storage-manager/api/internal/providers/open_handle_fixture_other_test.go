//go:build !linux

package providers

func scanTestProcessHandles(string, bool) (map[string]struct{}, bool) {
	panic("test process handle scan requires Linux")
}
