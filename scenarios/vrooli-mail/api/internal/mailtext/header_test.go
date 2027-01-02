package mailtext

import "testing"

func TestDecodeHeaderHandlesInternationalEncodedWords(t *testing.T) {
	for name, tc := range map[string]struct{ source, want string }{
		"utf8":           {"=?UTF-8?B?5pel5pys?=", "日本"},
		"windows":        {"=?windows-1252?Q?caf=E9?=", "café"},
		"adjacent words": {"=?UTF-8?B?5pel?= =?UTF-8?B?5pys?=", "日本"},
		"unencoded":      {"A plain subject", "A plain subject"},
	} {
		t.Run(name, func(t *testing.T) {
			got, ok := DecodeHeader(tc.source)
			if !ok || got != tc.want {
				t.Fatalf("got=%q ok=%v", got, ok)
			}
		})
	}
}

func TestDecodeHeaderRejectsUnsafeAndLossyWords(t *testing.T) {
	for name, value := range map[string]string{
		"unknown charset": "=?unknown?Q?test?=",
		"invalid utf8":    "=?UTF-8?B?/w==?=",
		"invalid ascii":   "=?US-ASCII?Q?=80?=",
		"encoded newline": "=?UTF-8?Q?line=0ABcc:_x?=",
		"raw injection":   "hello\r\nBcc: x",
	} {
		t.Run(name, func(t *testing.T) {
			if got, ok := DecodeHeader(value); ok {
				t.Fatalf("accepted %q", got)
			}
		})
	}
}

func TestParseAddressListDecodesDisplayNamesWithoutChangingRecipientCount(t *testing.T) {
	addresses, ok := ParseAddressList("=?windows-1252?Q?Doe=2C_Caf=E9?= <reader@example.test>")
	if !ok || len(addresses) != 1 || addresses[0].Name != "Doe, Café" || addresses[0].Address != "reader@example.test" {
		t.Fatalf("addresses=%+v ok=%v", addresses, ok)
	}
	if _, ok = ParseAddressList("=?UTF-8?Q?bad=0ABcc:_x?= <reader@example.test>"); ok {
		t.Fatal("encoded newline in display name accepted")
	}
}
