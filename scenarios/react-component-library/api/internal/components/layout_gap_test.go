package components

import "testing"

func TestUnsupportedLayoutGap(t *testing.T) {
	const prefix = "import { Stack } from '@vrooli/react-component-library/Stack/1';"
	for _, s := range []string{`<Stack gap="1rem">`, "<Stack\n gap='12px'/>"} {
		if unsupportedLayoutGap(prefix+s) == "" {
			t.Error(s)
		}
	}
	for _, s := range []string{prefix + `<Stack gap="xs"/>`, prefix + `<Grid gap="2rem"/>`, `<Stack gap="12px"/>`} {
		if unsupportedLayoutGap(s) != "" {
			t.Error(s)
		}
	}
}
