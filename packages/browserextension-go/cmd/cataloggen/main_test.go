package main

import (
	"bytes"
	browserextension "github.com/vrooli/vrooli/packages/browserextension-go"
	"os"
	"testing"
)

func TestBridgeCompanionsMatchCatalog(t *testing.T) {
	actual, err := os.ReadFile("../../../../scenarios/device-control/extension/companions.js")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(actual, companions(browserextension.InHouseExtensions)) {
		t.Fatal("bridge inventory drifted, regenerate with go run ./cmd/cataloggen")
	}
}
