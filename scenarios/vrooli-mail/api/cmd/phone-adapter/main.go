// Command phone-adapter is the persona channel adapter for the phone channel.
// It implements persona's exact contract (POST /v1/health, /v1/code,
// /v1/send) so PERSONA_SMS_ADAPTER_URL (or PERSONA_DEVICE_ADAPTER_URL) can
// point at it.
//
// Environment:
//
//	VROOLI_MAIL_PHONE_ADAPTER_ADDR   listen address (default ":8099")
//	VROOLI_MAIL_PHONE_ADAPTER_TOKEN  optional bearer token required on requests
//
// It reads the same scenario database as the API and never stores a code.
package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/vrooli/api-core/database"
	_ "modernc.org/sqlite"

	internalphone "vrooli-mail/internal/phone"
	"vrooli-mail/internal/phoneadapter"
	"vrooli-mail/internal/settings"
)

func main() {
	ctx := context.Background()
	addr := strings.TrimSpace(os.Getenv("VROOLI_MAIL_PHONE_ADAPTER_ADDR"))
	if addr == "" {
		addr = ":8099"
	}
	db, err := database.Open(ctx, database.Config{
		Driver:       database.DriverSQLite,
		Scenario:     "vrooli-mail",
		MaxOpenConns: 1,
		MaxIdleConns: 1,
	})
	if err != nil {
		log.Fatalf("phone-adapter: database connection failed: %v", err)
	}
	defer db.Close()

	// The code permission is the same installation policy the API enforces.
	// A failure to load it denies codes rather than widening access.
	policyStore, policyErr := loadPolicyStore(db)
	if policyErr != nil {
		log.Printf("phone-adapter: settings unavailable, phone codes denied: %v", policyErr)
	}

	codes := internalphone.PhoneCodeService{
		Messages: internalphone.MessageStore{DB: db, Now: time.Now},
		Accounts: internalphone.NewSQLRepository(db),
		Allow: internalphone.PhoneCodePolicyFunc(func(ctx context.Context) (bool, error) {
			if policyErr != nil {
				return false, policyErr
			}
			p, err := policyStore.Read(ctx)
			if err != nil {
				return false, err
			}
			now := time.Now()
			return p.ReadAllowed(now) && p.ReadCodesAllowed(now), nil
		}),
		Now: time.Now,
	}
	adapter := phoneadapter.Adapter{
		Resolver: phoneadapter.SQLResolver{Repo: internalphone.NewSQLRepository(db)},
		Codes:    codes,
		Token:    strings.TrimSpace(os.Getenv("VROOLI_MAIL_PHONE_ADAPTER_TOKEN")),
		Now:      time.Now,
	}
	srv := &http.Server{Addr: addr, Handler: adapter.Handler(), ReadHeaderTimeout: 10 * time.Second}
	log.Printf("phone-adapter: listening on %s", addr)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("phone-adapter: %v", err)
	}
}

func loadPolicyStore(db *database.RoutedDB) (settings.Store, error) {
	root, err := settings.ScenarioRoot()
	if err != nil {
		return settings.Store{}, err
	}
	policy, err := settings.Load(root)
	if err != nil {
		return settings.Store{}, err
	}
	return settings.Store{DB: db, Defaults: policy}, nil
}
