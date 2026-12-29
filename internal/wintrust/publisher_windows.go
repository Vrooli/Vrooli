// Package wintrust validates local Windows publishers through the native
// trust provider. It never runs the candidate or requests an interactive grant.
package wintrust

import (
	"errors"
	"fmt"
	"slices"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	crypt32          = windows.NewLazySystemDLL("crypt32.dll")
	cryptMsgGetParam = crypt32.NewProc("CryptMsgGetParam")
	cryptMsgClose    = crypt32.NewProc("CryptMsgClose")
)

// VerifyMicrosoftPublisher checks cached Authenticode trust without any UI,
// network access or loading the executable. Restrict acceptable signer names
// to the Microsoft publishers authorized by the calling product.
func VerifyMicrosoftPublisher(path string, publishers ...string) error {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	info := windows.WinTrustFileInfo{FilePath: p}
	info.Size = uint32(unsafe.Sizeof(info))
	trust := windows.WinTrustData{UIChoice: windows.WTD_UI_NONE, UnionChoice: windows.WTD_CHOICE_FILE, FileOrCatalogOrBlobOrSgnrOrCert: unsafe.Pointer(&info), StateAction: windows.WTD_STATEACTION_VERIFY, ProvFlags: windows.WTD_CACHE_ONLY_URL_RETRIEVAL | windows.WTD_REVOCATION_CHECK_NONE}
	trust.Size = uint32(unsafe.Sizeof(trust))
	action := windows.GUID{Data1: 0x00aac56b, Data2: 0xcd44, Data3: 0x11d0, Data4: [8]byte{0x8c, 0xc2, 0x00, 0xc0, 0x4f, 0xc2, 0x95, 0xee}}
	err = windows.WinVerifyTrustEx(0, &action, &trust)
	defer func() {
		trust.StateAction = windows.WTD_STATEACTION_CLOSE
		_ = windows.WinVerifyTrustEx(0, &action, &trust)
	}()
	if err != nil {
		return err
	}
	var store, msg windows.Handle
	var encoding uint32
	if err := windows.CryptQueryObject(windows.CERT_QUERY_OBJECT_FILE, unsafe.Pointer(p), windows.CERT_QUERY_CONTENT_FLAG_PKCS7_SIGNED_EMBED, windows.CERT_QUERY_FORMAT_FLAG_BINARY, 0, &encoding, nil, nil, &store, &msg, nil); err != nil {
		return err
	}
	defer windows.CertCloseStore(store, 0)
	defer cryptMsgClose.Call(uintptr(msg))
	// CMSG_SIGNER_CERT_INFO_PARAM binds the actual signer, not an arbitrary
	// Microsoft certificate included as a decoy in a PKCS7 certificate set.
	var n uint32
	r, _, e := cryptMsgGetParam.Call(uintptr(msg), 7, 0, 0, uintptr(unsafe.Pointer(&n)))
	if r == 0 || n == 0 || n > 1<<20 {
		return fmt.Errorf("read runtime signer identity: %v", e)
	}
	data := make([]byte, n)
	r, _, e = cryptMsgGetParam.Call(uintptr(msg), 7, 0, uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&n)))
	if r == 0 {
		return fmt.Errorf("read runtime signer certificate: %v", e)
	}
	cert, err := windows.CertFindCertificateInStore(store, encoding, 0, windows.CERT_FIND_SUBJECT_CERT, unsafe.Pointer(&data[0]), nil)
	if err != nil {
		return err
	}
	defer windows.CertFreeCertificateContext(cert)
	count := windows.CertGetNameString(cert, windows.CERT_NAME_SIMPLE_DISPLAY_TYPE, 0, nil, nil, 0)
	if count == 0 || count > 4096 {
		return errors.New("runtime signer name unavailable")
	}
	name := make([]uint16, count)
	windows.CertGetNameString(cert, windows.CERT_NAME_SIMPLE_DISPLAY_TYPE, 0, nil, &name[0], count)
	signer := windows.UTF16ToString(name)
	if (signer != "Microsoft Corporation" && signer != "Microsoft Windows") || !slices.Contains(publishers, signer) {
		return errors.New("required Microsoft publisher not found")
	}
	return nil
}
