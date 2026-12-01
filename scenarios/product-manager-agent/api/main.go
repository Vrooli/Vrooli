package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"log"
	"net/http"
	"os"
	schema "product-manager-api/internal/product"
	"time"

	_ "github.com/lib/pq"
	"github.com/redis/go-redis/v9"
	"github.com/vrooli/api-core/apihttp"
	"github.com/vrooli/api-core/database"
	"github.com/vrooli/api-core/health"
	"github.com/vrooli/api-core/preflight"
	redisconfig "github.com/vrooli/api-core/redis"
	"github.com/vrooli/api-core/server"
)

// App represents the application context
type App struct {
	DB          *sql.DB
	RedisClient *redis.Client
	QdrantURL   string
}

func main() {
	// Preflight checks - must be first, before any initialization
	if preflight.Run(preflight.Config{
		ScenarioName: "product-manager-agent",
	}) {
		return // Process was re-exec'd after rebuild
	}

	// Initialize database
	db, err := initDB()
	if err != nil {
		log.Fatalf("Failed to initialize database: %v", err)
	}

	// Initialize Redis
	redisClient := initRedis()

	// Qdrant URL - REQUIRED, no defaults
	qdrantURL := os.Getenv("QDRANT_URL")
	if qdrantURL == "" {
		log.Fatal("❌ QDRANT_URL environment variable is required")
	}

	// Create app instance
	app := &App{
		DB:          db,
		RedisClient: redisClient,
		QdrantURL:   qdrantURL,
	}

	handler := newApplicationHandler(app)

	// Start server with graceful shutdown

	if err := database.EnsureSchemas(context.Background(), db, database.SchemaProviderFunc(schema.Schema)); err != nil {
		log.Fatalf("database schema initialization failed: %v", err)
	}
	if err := server.Run(server.Config{
		Handler: handler,
		Cleanup: func(ctx context.Context) error {
			redisClient.Close()
			return db.Close()
		},
	}); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}

func newApplicationHandler(app *App) http.Handler {
	mux := http.NewServeMux()

	// Health endpoint
	healthHandler := health.New().Version("1.0.0").Check(health.DB(app.DB), health.Critical).Handler()
	mux.HandleFunc("/health", corsMiddleware(healthHandler))

	// Feature management
	mux.HandleFunc("/api/features", corsMiddleware(app.featuresHandler))
	mux.HandleFunc("/api/features/prioritize", corsMiddleware(app.prioritizeHandler))
	mux.HandleFunc("/api/features/rice", corsMiddleware(app.riceScoreHandler))

	// Roadmap management
	mux.HandleFunc("/api/roadmap", corsMiddleware(app.roadmapHandler))
	mux.HandleFunc("/api/roadmap/generate", corsMiddleware(app.generateRoadmapHandler))

	// Sprint planning
	mux.HandleFunc("/api/sprint/plan", corsMiddleware(app.sprintPlanHandler))
	mux.HandleFunc("/api/sprint/current", corsMiddleware(app.currentSprintHandler))

	// Analysis endpoints
	mux.HandleFunc("/api/market/analyze", corsMiddleware(app.marketAnalysisHandler))
	mux.HandleFunc("/api/competitor/analyze", corsMiddleware(app.competitorAnalysisHandler))
	mux.HandleFunc("/api/feedback/analyze", corsMiddleware(app.feedbackAnalysisHandler))
	mux.HandleFunc("/api/roi/calculate", corsMiddleware(app.roiCalculationHandler))
	mux.HandleFunc("/api/decision/analyze", corsMiddleware(app.decisionAnalysisHandler))

	// Dashboard
	mux.HandleFunc("/api/dashboard", corsMiddleware(app.dashboardHandler))

	return apihttp.SecurityHeaders(mux)
}

func initDB() (*sql.DB, error) {
	return database.Connect(context.Background(), database.Config{
		Driver: "postgres",
	})
}

func initRedis() *redis.Client {
	resolved, err := redisconfig.Resolve(os.Getenv)
	if err != nil {
		log.Printf("Redis is unavailable: %v", err)
		return redis.NewClient(&redis.Options{Addr: "127.0.0.1:6379"})
	}
	opt := &redis.Options{Addr: resolved.Addr, Password: resolved.Password, DB: resolved.DB}

	client := redis.NewClient(opt)

	// Test connection
	ctx := context.Background()
	_, err = client.Ping(ctx).Result()
	if err != nil {
		log.Printf("Failed to connect to Redis: %v", err)
	}

	return client
}

// getEnv removed to prevent hardcoded defaults

func corsMiddleware(handler http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")

		if r.Method == "OPTIONS" {
			w.WriteHeader(http.StatusOK)
			return
		}

		handler(w, r)
	}
}

func (app *App) featuresHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case "GET":
		app.getFeatures(w, r)
	case "POST":
		app.createFeature(w, r)
	case "PUT":
		app.updateFeature(w, r)
	default:
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
	}
}

func (app *App) getFeatures(w http.ResponseWriter, r *http.Request) {
	features, err := app.fetchFeatures()
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(features)
}

func (app *App) createFeature(w http.ResponseWriter, r *http.Request) {
	var feature Feature
	if err := json.NewDecoder(r.Body).Decode(&feature); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Calculate RICE score
	feature.Score = app.calculateRICE(&feature)
	feature.CreatedAt = time.Now()
	feature.UpdatedAt = time.Now()

	// Store in database
	if err := app.storeFeature(&feature); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(feature)
}

func (app *App) updateFeature(w http.ResponseWriter, r *http.Request) {
	var feature Feature
	if err := json.NewDecoder(r.Body).Decode(&feature); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Recalculate RICE score
	feature.Score = app.calculateRICE(&feature)
	feature.UpdatedAt = time.Now()

	// Update in database
	if err := app.updateFeatureDB(&feature); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(feature)
}

func dashboardHandler(w http.ResponseWriter, r *http.Request) {
	dashboard := map[string]interface{}{
		"metrics": map[string]interface{}{
			"active_features":    24,
			"sprint_progress":    87,
			"avg_priority_score": 4.2,
			"projected_roi":      125000,
		},
		"recent_decisions": []string{
			"Migrate to TypeScript",
			"Implement WebSocket support",
		},
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(dashboard)
}

func prioritizeHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	var features []Feature
	if err := json.NewDecoder(r.Body).Decode(&features); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Calculate RICE scores
	for i := range features {
		score := float64(features[i].Reach*features[i].Impact) * features[i].Confidence / float64(features[i].Effort)
		features[i].Score = score

		// Assign priority based on score
		if score > 1000 {
			features[i].Priority = "CRITICAL"
		} else if score > 500 {
			features[i].Priority = "HIGH"
		} else if score > 100 {
			features[i].Priority = "MEDIUM"
		} else {
			features[i].Priority = "LOW"
		}
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(features)
}
