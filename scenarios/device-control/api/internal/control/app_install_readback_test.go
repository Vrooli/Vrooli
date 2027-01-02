package control

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/vrooli/vrooli/scenarios/device-control/api/internal/androidartifact"
)

func TestInstallAppSeparatesAcceptanceFromPostErrorPackageReadback(t *testing.T) {
	service, fixture := launchService(t, "")
	fixture.installVersion = 42
	fixture.installVersionName = "4.2"
	fixture.installErr = errors.New("transport closed after install dispatch")
	fixture.applyInstallError = true
	service.apkInspector = fixedAPK{identity: androidartifact.APKIdentity{PackageName: "com.example.app", VersionName: "4.2", VersionCode: 42}}
	apk := filepath.Join(t.TempDir(), "app.apk")
	if err := os.WriteFile(apk, []byte("apk"), 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := service.InstallApp(context.Background(), InstallAppRequest{Device: "target", APK: apk})
	if err != nil {
		t.Fatalf("InstallApp infrastructure error: %v", err)
	}
	if result.Status != "failed" || result.Outcome.DispatchStatus != "adapter_error" {
		t.Fatalf("result status/dispatch=%q/%q, want failed/adapter_error", result.Status, result.Outcome.DispatchStatus)
	}
	if result.Outcome.ObservationStatus != "matching" || result.ObservedVersionName != "4.2" || result.ObservedVersionCode != 42 {
		t.Fatalf("outcome/readback=%+v, want exact current package identity", result)
	}
	if result.Outcome.DispatchStatus != "adapter_error" || result.Outcome.ObservationStatus != "matching" || result.Outcome.PostconditionStatus != "verified" || result.Outcome.CausalityStatus != "unproven" {
		t.Fatalf("typed outcome=%+v, want adapter uncertainty separate from matching state", result.Outcome)
	}
	if fixture.installs != 1 {
		t.Fatalf("install dispatches=%d, want one; adapter error must not replay install", fixture.installs)
	}
}

func TestInstallAppRejectsVersionNameMismatchDespiteMatchingVersionCode(t *testing.T) {
	service, fixture := launchService(t, "")
	fixture.installVersion = 42
	fixture.installVersionName = "4.1"
	service.apkInspector = fixedAPK{identity: androidartifact.APKIdentity{PackageName: "com.example.app", VersionName: "4.2", VersionCode: 42}}
	apk := filepath.Join(t.TempDir(), "app.apk")
	if err := os.WriteFile(apk, []byte("apk"), 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := service.InstallApp(context.Background(), InstallAppRequest{Device: "target", APK: apk})
	if err != nil {
		t.Fatalf("InstallApp infrastructure error: %v", err)
	}
	if result.Status != "failed" || result.Outcome.DispatchStatus != "acknowledged" || result.Outcome.ObservationStatus != "mismatching" {
		t.Fatalf("result=%+v, want accepted command with mismatched package identity", result)
	}
	if result.Outcome.DispatchStatus != "acknowledged" || result.Outcome.ObservationStatus != "mismatching" || result.Outcome.PostconditionStatus != "failed" {
		t.Fatalf("typed outcome=%+v, want acknowledged dispatch with mismatching readback", result.Outcome)
	}
	if fixture.installs != 1 {
		t.Fatalf("install dispatches=%d, want one", fixture.installs)
	}
}

func TestInstallAppRejectsReadbackForDifferentPackageIdentity(t *testing.T) {
	service, fixture := launchService(t, "com.example.app")
	fixture.installVersion = 42
	fixture.installVersionName = "4.2"
	fixture.packageStatePackage = "com.example.other"
	service.apkInspector = fixedAPK{identity: androidartifact.APKIdentity{PackageName: "com.example.app", VersionName: "4.2", VersionCode: 42}}
	apk := filepath.Join(t.TempDir(), "app.apk")
	if err := os.WriteFile(apk, []byte("apk"), 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := service.InstallApp(context.Background(), InstallAppRequest{Device: "target", APK: apk})
	if err != nil {
		t.Fatalf("InstallApp infrastructure error: %v", err)
	}
	if result.Status != "failed" || result.Outcome.DispatchStatus != "acknowledged" || result.Outcome.ObservationStatus != "mismatching" || result.ObservedPackage != "com.example.other" {
		t.Fatalf("result=%+v, want failed verification with mismatched package readback", result)
	}
	if fixture.installs != 1 {
		t.Fatalf("install dispatches=%d, want one", fixture.installs)
	}
}

func TestInstallAppMarksUnavailablePackageReadbackAndDoesNotReplay(t *testing.T) {
	service, fixture := launchService(t, "")
	fixture.installVersion = 42
	fixture.installVersionName = "4.2"
	fixture.packageStateErr = errors.New("package manager unavailable")
	service.apkInspector = fixedAPK{identity: androidartifact.APKIdentity{PackageName: "com.example.app", VersionName: "4.2", VersionCode: 42}}
	apk := filepath.Join(t.TempDir(), "app.apk")
	if err := os.WriteFile(apk, []byte("apk"), 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := service.InstallApp(context.Background(), InstallAppRequest{Device: "target", APK: apk})
	if err != nil {
		t.Fatalf("InstallApp infrastructure error: %v", err)
	}
	if result.Status != "failed" || result.Outcome.DispatchStatus != "acknowledged" || result.Outcome.ObservationStatus != "unavailable" {
		t.Fatalf("result=%+v, want accepted command with unavailable typed readback", result)
	}
	if fixture.installs != 1 {
		t.Fatalf("install dispatches=%d, want one", fixture.installs)
	}
}
