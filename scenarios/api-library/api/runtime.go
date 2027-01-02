package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/mux"
	"github.com/redis/go-redis/v9"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/health"
	coreRedis "github.com/vrooli/api-core/redis"
	"github.com/vrooli/api-core/storage"
	schema "github.com/vrooli/scenarios/api-library/api/internal/api"
	"github.com/vrooli/scenarios/api-library/api/internal/repository"
)

func initDB() {
	var err error
	db, err = database.Open(context.Background(), database.Config{
		Driver: "postgres", Scenario: "api-library", MaxOpenConns: 50, MaxIdleConns: 10, ConnMaxLifetime: 30 * time.Minute,
	})
	if err != nil {
		slog.Error("database connection failed", "error", err)
		os.Exit(1)
	}

	// Set connection pool settings with better values
	slog.Info("database connection pool established")

	// Initialize database schema
	if err := initializeSchema(); err != nil {
		slog.Warn("failed to initialize schema", "error", err)
		// Continue anyway as schema might already exist
	}
}

func initRedisCache() {
	// Redis is optional - if not available, caching will be disabled
	redisConfig, err := coreRedis.Resolve(os.Getenv)
	if err != nil {
		slog.Warn("Redis configuration unavailable; caching disabled", "error", err)
		return
	}

	redisClient = redis.NewClient(&redis.Options{
		Addr: redisConfig.Addr, DB: redisConfig.DB, Password: redisConfig.Password,
	})

	// Test Redis connection
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	if err := redisClient.Ping(ctx).Err(); err != nil {
		slog.Warn("Redis unavailable; caching disabled", "error", err)
		redisClient = nil
		cacheEnabled = false
	} else {
		slog.Info("Redis cache enabled", "address", redisConfig.Addr)
		cacheEnabled = true
	}
}

// Cache helper functions
// Each API instance owns a random cache namespace. Rotating its generation
// also isolates late responses from requests that started before a change.
var (
	searchInstance   = uuid.NewString()
	searchGeneration atomic.Uint64
)

func searchCacheKey(params SearchParams) string {
	data, _ := json.Marshal(params)
	hash := sha256.Sum256(data)
	namespace, err := storage.ResolveNamespace(storage.NamespaceConfig{FallbackScenario: "api-library"})
	if err != nil {
		return ""
	}
	key, err := namespace.RedisKey("search", searchInstance, fmt.Sprint(searchGeneration.Load()), hex.EncodeToString(hash[:]))
	if err != nil {
		return ""
	}
	return key
}

func invalidateSearchCache() { searchGeneration.Add(1) }

func getFromCache(ctx context.Context, key string) ([]byte, error) {
	if !cacheEnabled || redisClient == nil || key == "" {
		return nil, fmt.Errorf("cache disabled")
	}

	result, err := redisClient.Get(ctx, key).Result()
	if err == redis.Nil {
		return nil, fmt.Errorf("key not found")
	} else if err != nil {
		return nil, err
	}

	return []byte(result), nil
}

func setCache(ctx context.Context, key string, value interface{}, expiration time.Duration) error {
	if !cacheEnabled || redisClient == nil || key == "" {
		return nil // Silently skip if cache is disabled
	}

	data, err := json.Marshal(value)
	if err != nil {
		return err
	}

	return redisClient.Set(ctx, key, data, expiration).Err()
}

func initializeSchema() error {
	if err := database.EnsureSchemas(context.Background(), db, database.SchemaProviderFunc(schema.Schema)); err != nil {
		return fmt.Errorf("apply api-library schema: %w", err)
	}

	if err := repository.New(db).SeedCatalog(context.Background()); err != nil {
		slog.Warn("failed to insert seed data", "error", err)
	}

	return nil
}

func setupRouter() *mux.Router {
	router := mux.NewRouter()

	// Health check
	healthBuilder := health.New().Version("1.0.0")
	if db != nil {
		healthBuilder = healthBuilder.Check(health.DB(db.Primary()), health.Critical)
	}
	healthHandler := healthBuilder.Handler()
	router.HandleFunc("/health", healthHandler).Methods("GET")

	registerRoutes(router, time.Now, os.Getenv)

	return router
}

// Handlers
