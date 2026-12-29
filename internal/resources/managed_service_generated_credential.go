package resources

import (
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/vrooli/vrooli/internal/credentialauthority"
	"github.com/vrooli/vrooli/internal/credentialspec"
	resourceenv "github.com/vrooli/vrooli/internal/resources/env"
	manifestpkg "github.com/vrooli/vrooli/internal/resources/manifest"
	credentialclient "github.com/vrooli/vrooli/packages/credential-authority-go"
)

const generatedBootstrapPasswordBytes = 32

// ensureGeneratedBootstrapPassword makes the password a managed service is first
// set up with, when its manifest declares that password as generated: no person
// could know it. It is written only while the service holds no data and the
// credential store holds no value, so it is never replaced. Data that was set up
// before this keeps the password it has. A private copy is kept on this computer so
// that a restart without the credential store does not take it from the apps.
//
// The caller holds the service's lifecycle lock.
func ensureGeneratedBootstrapPassword(controller *Controller, manifest ResourceManifest) error {
	descriptor, ok := manifestpkg.GeneratedServicePassword(manifest)
	if !ok {
		return nil
	}
	bootstrap := manifest.ManagedService.Bootstrap
	paths := managedServiceEnvValues(resourceEnvForResource(controller.Root, controller.Home, manifest.Name))
	dataRoot, credentialRoot := strings.TrimSpace(paths["RESOURCE_DATA_DIR"]), strings.TrimSpace(paths["RESOURCE_CREDENTIAL_DIR"])
	if dataRoot == "" || credentialRoot == "" {
		return fmt.Errorf("%s: cannot tell whether data exists, so no password was made", manifest.Name)
	}
	_, markerErr := os.Stat(filepath.Join(dataRoot, filepath.FromSlash(bootstrap.Marker)))
	if markerErr != nil && !errors.Is(markerErr, os.ErrNotExist) {
		return fmt.Errorf("%s: cannot tell whether data exists, so no password was made: %w", manifest.Name, markerErr)
	}
	return ensureBootstrapPasswordStored(manifest, descriptor, markerErr == nil, dataRoot, credentialRoot)
}

func ensureBootstrapPasswordStored(manifest ResourceManifest, descriptor credentialspec.Descriptor, hasData bool, dataRoot, credentialRoot string) error {
	resource := manifest.Name
	identity, err := credentialauthority.ParseIdentity(descriptor.LogicalID)
	if err != nil {
		return fmt.Errorf("%s generated password: %w", resource, err)
	}
	authority, err := credentialclient.Default()
	var value string
	if err == nil {
		// Data that exists is the witness: it was set up with a password, so
		// none is ever made for it.
		value, err = authority.ResolveOrMint(identity, descriptor.ResolvedField(), dataWitness(hasData), func() (string, error) {
			// URL-safe: the password is also used inside connection strings.
			return credentialclient.RandomBase64(generatedBootstrapPasswordBytes)
		})
	}
	var refused *credentialclient.MintRefusedError
	switch {
	case errors.As(err, &refused):
		_, copyErr := os.Stat(filepath.Join(credentialRoot, resourceenv.ServicePasswordCopy))
		switch {
		case !errors.Is(copyErr, os.ErrNotExist):
		case resourceenv.HasMadePassword(manifest, dataRoot):
			log.Printf("%s: this data was given a password that this computer does not have, so its apps cannot sign in. Restore it with `vrooli credentials recovery restore --input <your recovery bundle>`.", resource)
		default:
			log.Printf("%s: this data was set up before Vrooli made its own password, so it keeps the public default one and goes on working. To give it a password of its own, run `resource-%s content change-password`, then restart your apps.", resource, resource)
		}
		return nil
	case err != nil && hasData:
		// An unreachable store must not stop data that already exists.
		return nil
	case err != nil:
		return fmt.Errorf("%s: the password for new data cannot be saved, so nothing was set up; run `vrooli credentials doctor`: %w", resource, err)
	}
	if err := resourceenv.KeepServicePasswordCopy(credentialRoot, value); err != nil {
		if hasData {
			log.Printf("%s: could not keep the private copy of the data password; apps will need the credential store after the next restart: %v", resource, err)
			return nil
		}
		return fmt.Errorf("%s: the new password could not be kept beside the data, so nothing was set up: %w", resource, err)
	}
	if hasData {
		markMadeBootstrapPassword(manifest, dataRoot)
	}
	return nil
}

// markMadeBootstrapPassword marks data that has a made password. A failure costs
// only the plain explanation after a restore without the password.
func markMadeBootstrapPassword(manifest ResourceManifest, dataRoot string) {
	if _, ok := manifestpkg.GeneratedServicePassword(manifest); !ok {
		return
	}
	if err := resourceenv.MarkMadePassword(manifest, dataRoot); err != nil {
		log.Printf("%s: could not mark the data as having a made password: %v", manifest.Name, err)
	}
}

// dataWitness reports that a password was set whenever the service holds data.
type dataWitness bool

func (w dataWitness) Minted(credentialclient.Identity, string) (bool, error) { return bool(w), nil }

func (dataWitness) RecordMint(credentialclient.Identity, string) error { return nil }
