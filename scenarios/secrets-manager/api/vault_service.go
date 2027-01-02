package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/mux"
	"github.com/vrooli/api-core/database"
	credentialsconnect "github.com/vrooli/vrooli/packages/proto/gen/go/secrets-manager/v1/credentials/credentials_v1connect"
	"golang.org/x/crypto/bcrypt"
	"secrets-manager-api/internal/envx"
)

const accountEnv = "SECRETS_MANAGER_VAULT_ACCOUNT"

// No execution of development rebuilds, no shared database, and no calls to
// the host's vault-key resolver in the separately supervised service.
type vaultCustody struct {
	Account  string `json:"account_id"`
	Key      []byte `json:"key"`
	Verifier string `json:"verifier"`
}

func custodyPath() (string, string, error) {
	account, err := user.Current()
	if err != nil {
		return "", "", err
	}
	expected := os.Getenv(accountEnv)
	if err := validateServiceAccounts(account.Uid, expected, os.Getenv("SECRETS_MANAGER_AGENT_ACCOUNT")); err != nil {
		return "", "", err
	}
	dir := os.Getenv("APP_DATA_DIR")
	if !filepath.IsAbs(dir) || filepath.Clean(dir) != dir {
		return "", "", errors.New("vault service requires an absolute private APP_DATA_DIR")
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil || real != dir {
		return "", "", errors.New("vault service requires a canonical directory without symlinks")
	}
	if err := checkVaultAccess(dir, expected, true); err != nil {
		return "", "", err
	}
	return filepath.Join(dir, "custody.json"), expected, nil
}

func readVerifier(r io.Reader) (string, error) {
	raw, err := io.ReadAll(io.LimitReader(r, 75))
	if err != nil {
		return "", err
	}
	defer clear(raw)
	passphrase := strings.TrimSuffix(strings.TrimSuffix(string(raw), "\n"), "\r")
	if len(strings.TrimSpace(passphrase)) < 12 || len(passphrase) > 72 || strings.ContainsAny(passphrase, "\r\n") {
		return "", errors.New("provide a single passphrase of 12 to 72 bytes on stdin")
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(passphrase), 12)
	return string(hash), err
}

func initializeCustody(path, account string, r io.Reader) error {
	verifier, err := readVerifier(r)
	if err != nil {
		return err
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if err := json.NewEncoder(f).Encode(vaultCustody{account, key, verifier}); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

func loadCustody(path, account string) (vaultCustody, error) {
	var c vaultCustody
	if err := checkVaultAccess(path, account, false); err != nil {
		return c, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return c, err
	}
	defer clear(raw)
	if json.Unmarshal(raw, &c) != nil || len(c.Key) != 32 || c.Account != account {
		return vaultCustody{}, errors.New("invalid vault custody file or account mismatch")
	}
	if cost, err := bcrypt.Cost([]byte(c.Verifier)); err != nil || cost < 12 || cost > 16 {
		return vaultCustody{}, errors.New("invalid vault verifier")
	}
	return c, nil
}

// newPrivateVaultHandlers wires the isolated vault's handlers. It mirrors the
// public handlers, including the host credential inventory, so the
// "Project keys" list is identical on every origin and in every mode. In open
// testing mode the inventory includes the credential values; in strict mode it
// is metadata only.
func newPrivateVaultHandlers(manager *PasswordManager) *passwordManagerHandlers {
	return &passwordManagerHandlers{
		manager:         manager,
		backupEvidence:  productionRecoveryEvidence,
		hostCredentials: hostCredentialInventory,
	}
}

func isolatedVaultHandler(db *database.RoutedDB, c vaultCustody) (http.Handler, error) {
	ctx := context.Background()
	// A saved unlocked flag or outstanding proof never survives a restart.
	if _, err := db.ExecContext(ctx, `UPDATE pm_vaults SET status='locked' WHERE status='unlocked'`); err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, `UPDATE pm_assurance_tokens SET consumed_at=CURRENT_TIMESTAMP WHERE consumed_at IS NULL`); err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, privateSchema); err != nil {
		return nil, err
	}
	var override string
	if err := db.QueryRowContext(ctx, `SELECT verifier FROM pm_private_setup WHERE id=1`).Scan(&override); err != nil {
		return nil, err
	}
	if override != "" {
		if cost, err := bcrypt.Cost([]byte(override)); err != nil || cost < 12 || cost > 16 {
			return nil, errors.New("invalid private verifier")
		}
		c.Verifier = override
	}
	manager := passwordManagerWithKey(db, c.Key, []byte(c.Verifier))
	manager.SetTrustedBrowserExecutor(newBrowserDriverExecutor())
	h := newPrivateVaultHandlers(manager)
	router := mux.NewRouter()
	api := router.PathPrefix("/api/v1").Subrouter()
	h.RegisterRoutes(api)

	path, handler := credentialsconnect.NewCredentialBrokerServiceHandler(newCredentialBrokerConnectHandler(h))
	router.PathPrefix(path).Handler(handler)
	return privateAPI(db, manager, router), nil
}

func vaultService(args []string) error {
	if len(args) == 1 && args[0] == "vault-hash" {
		hash, err := readVerifier(os.Stdin)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintln(os.Stdout, hash)
		return err
	}
	path, account, err := custodyPath()
	if err != nil {
		return err
	}
	if len(args) == 1 && args[0] == "vault-init" {
		return initializeCustody(path, account, os.Stdin)
	}
	if len(args) != 0 && (len(args) != 1 || args[0] != "vault-serve") {
		return errors.New("unexpected vault service arguments")
	}
	return servePrivateVault(path, account)
}

func servePrivateVault(path, account string) error {
	c, err := loadCustody(path, account)
	if err != nil {
		return err
	}
	if err := os.Setenv(PolicySettingsEnvironment, filepath.Join(filepath.Dir(path), "authorization.json")); err != nil {
		return err
	}
	authorizationPolicy = newPolicyStore(envx.OS{})
	port, err := strconv.ParseUint(os.Getenv("API_PORT"), 10, 16)
	if err != nil || port == 0 {
		return errors.New("valid API_PORT required")
	}
	db, err := openDesktopDatabase(context.Background())
	if err != nil {
		return err
	}
	defer db.Close()
	handler, err := isolatedVaultHandler(db, c)
	if err != nil {
		return err
	}
	host := net.JoinHostPort("127.0.0.1", strconv.Itoa(int(port)))
	assets, err := os.OpenRoot(os.Getenv("SECRETS_MANAGER_VAULT_UI"))
	if err != nil {
		return fmt.Errorf("open installed vault UI: %w", err)
	}
	defer assets.Close()
	site, err := privateSite(handler, assets.FS(), host)
	if err != nil {
		return err
	}
	server := &http.Server{Addr: host, Handler: site, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, IdleTimeout: time.Minute}
	return server.ListenAndServe()
}

func validateServiceAccounts(current, expected, agent string) error {
	if expected == "" || expected != current || agent == "" || agent == expected || expected == "0" || expected == "S-1-5-18" {
		return errors.New("vault service requires its own configured non-root account and a distinct agent account ID")
	}
	if other, err := user.LookupId(agent); err != nil || other.Uid != agent || other.Uid == current {
		return errors.New("agent account ID must resolve locally")
	}
	return nil
}
