package main

import (
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/doganarif/govisual/store/mongodb/v2"
	"github.com/doganarif/govisual/store/postgres/v2"
	redisstore "github.com/doganarif/govisual/store/redis/v2"
	sqlitestore "github.com/doganarif/govisual/store/sqlite/v2"
	"github.com/doganarif/govisual/v3"
	_ "github.com/mattn/go-sqlite3" // Import your preferred SQLite driver
)

func main() {
	// Default storage is in-memory, but can be changed via environment variables
	var opts []govisual.Option

	// Add basic options
	opts = append(opts,
		govisual.WithMaxRequests(100),
		govisual.WithRequestBodyLogging(true),
		govisual.WithResponseBodyLogging(true),
	)

	// Check for storage configuration
	storageType := os.Getenv("GOVISUAL_STORAGE_TYPE")

	switch storageType {
	case "postgres":
		connStr := os.Getenv("GOVISUAL_PG_CONN")
		if connStr == "" {
			log.Fatal("PostgreSQL connection string not provided in GOVISUAL_PG_CONN")
		}
		tableName := os.Getenv("GOVISUAL_PG_TABLE")
		if tableName == "" {
			tableName = "govisual_requests"
		}
		st, err := postgres.New(connStr, tableName, 100)
		if err != nil {
			log.Fatalf("Failed to create PostgreSQL store: %v", err)
		}
		opts = append(opts, govisual.WithStore(st))
		log.Printf("Using PostgreSQL storage with table: %s", tableName)

	case "redis":
		connStr := os.Getenv("GOVISUAL_REDIS_CONN")
		if connStr == "" {
			log.Fatal("Redis connection string not provided in GOVISUAL_REDIS_CONN")
		}
		ttl := 86400 // 24 hours by default
		if ttlStr := os.Getenv("GOVISUAL_REDIS_TTL"); ttlStr != "" {
			var err error
			ttl, err = parseInt(ttlStr)
			if err != nil {
				log.Printf("Invalid TTL value: %s, using default of 86400 seconds", ttlStr)
				ttl = 86400
			}
		}
		st, err := redisstore.New(connStr, 100, ttl)
		if err != nil {
			log.Fatalf("Failed to create Redis store: %v", err)
		}
		opts = append(opts, govisual.WithStore(st))
		log.Printf("Using Redis storage with TTL: %d seconds", ttl)

	case "sqlite":
		connStr := os.Getenv("GOVISUAL_SQLITE_DBPATH")
		if connStr == "" {
			log.Fatal("SQLite database path not provided in GOVISUAL_SQLITE_DBPATH")
		}

		tableName := os.Getenv("GOVISUAL_SQLITE_TABLE")
		if tableName == "" {
			tableName = "govisual_requests"
		}

		st, err := sqlitestore.New(connStr, tableName, 100)
		if err != nil {
			log.Fatalf("Failed to create SQLite store: %v", err)
		}
		opts = append(opts, govisual.WithStore(st))
		log.Printf("Using SQLite storage with table: %s", tableName)

	case "sqlite_with_db":
		// This approach avoids SQLite driver registration conflicts
		// by using an existing database connection

		connStr := os.Getenv("GOVISUAL_SQLITE_DBPATH")
		if connStr == "" {
			log.Fatal("SQLite database path not provided in GOVISUAL_SQLITE_DBPATH")
		}

		tableName := os.Getenv("GOVISUAL_SQLITE_TABLE")
		if tableName == "" {
			tableName = "govisual_requests"
		}

		// Create a database connection using your preferred SQLite driver
		// Note: This example uses github.com/mattn/go-sqlite3 but you can use any driver
		db, err := sql.Open("sqlite3", connStr)
		if err != nil {
			log.Fatalf("Failed to open SQLite database: %v", err)
		}
		defer db.Close()

		// Test the connection
		if err := db.Ping(); err != nil {
			log.Fatalf("Failed to connect to SQLite database: %v", err)
		}

		// Pass the existing connection to govisual
		st, err := sqlitestore.NewWithDB(db, tableName, 100)
		if err != nil {
			log.Fatalf("Failed to create SQLite store: %v", err)
		}
		opts = append(opts, govisual.WithStore(st))
		log.Printf("Using SQLite storage with existing connection and table: %s", tableName)
	case "mongodb":
		uri := os.Getenv("GOVISUAL_MONGO_URI")
		database := os.Getenv("GOVISUAL_MONGO_DATABASE")
		collection := os.Getenv("GOVISUAL_MONGO_COLLECTION")
		st, err := mongodb.New(uri, database, collection, 100)
		if err != nil {
			log.Fatalf("Failed to create MongoDB store: %v", err)
		}
		opts = append(opts, govisual.WithStore(st))
	default:
		log.Println("Using in-memory storage (default)")
	}

	// Create a simple HTTP handler
	mux := http.NewServeMux()

	// Add some example routes
	mux.HandleFunc("/", homeHandler)
	mux.HandleFunc("/api/users", usersHandler)
	mux.HandleFunc("/api/products", productsHandler)

	// Wrap with GoVisual
	handler := govisual.Wrap(mux, opts...)

	// Start the server
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	log.Printf("Starting server on port %s", port)
	log.Printf("Access the dashboard at http://localhost:%s/__viz", port)

	if err := http.ListenAndServe(":"+port, handler); err != nil {
		log.Fatalf("Server error: %v", err)
	}
}

func parseInt(s string) (int, error) {
	var val int
	_, err := fmt.Sscanf(s, "%d", &val)
	return val, err
}

func homeHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}

	w.WriteHeader(http.StatusOK)
	w.Write([]byte("Welcome to GoVisual Multi-Storage Example!\n\n"))
	w.Write([]byte("Available endpoints:\n"))
	w.Write([]byte("- GET /api/users: List users\n"))
	w.Write([]byte("- POST /api/users: Create user (with JSON body)\n"))
	w.Write([]byte("- GET /api/products: List products\n"))
	w.Write([]byte("- POST /api/products: Create product (with JSON body)\n"))
	w.Write([]byte("\nAccess the dashboard at /__viz\n"))
}

func usersHandler(w http.ResponseWriter, r *http.Request) {
	// Simulate some processing time
	time.Sleep(50 * time.Millisecond)

	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"users": [{"id": 1, "name": "Alice"}, {"id": 2, "name": "Bob"}]}`))

	case http.MethodPost:
		// Simulate request processing
		time.Sleep(100 * time.Millisecond)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"id": 3, "name": "New User", "created": true}`))

	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}

func productsHandler(w http.ResponseWriter, r *http.Request) {
	// Simulate some processing time
	time.Sleep(75 * time.Millisecond)

	switch r.Method {
	case http.MethodGet:
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"products": [{"id": 1, "name": "Laptop"}, {"id": 2, "name": "Phone"}]}`))

	case http.MethodPost:
		// Simulate request processing
		time.Sleep(125 * time.Millisecond)

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"id": 3, "name": "New Product", "created": true}`))

	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
	}
}
