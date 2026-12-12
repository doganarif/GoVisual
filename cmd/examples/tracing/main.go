// The tracing example uses only public GoVisual APIs. All data stays local.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"time"

	gv "github.com/doganarif/govisual/v3"
	"github.com/mattn/go-sqlite3"
)

func loggingMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.Path)
		next.ServeHTTP(w, r)
	})
}

// A local fixture. Add ?blocked=1 to see a short circuit in the timeline.
func authMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(10 * time.Millisecond)
		if r.URL.Query().Get("blocked") == "1" {
			gv.Event(r.Context(), "Access denied")
			http.Error(w, "demo access denied", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func newDatabase() (*sql.DB, error) {
	sql.Register("traced-sqlite", gv.WrapDriver(&sqlite3.SQLiteDriver{}))
	db, err := sql.Open("traced-sqlite", ":memory:")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`
  CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT, email TEXT, created_at DATETIME DEFAULT CURRENT_TIMESTAMP);
  INSERT INTO users (name, email) VALUES
   ('John Doe','john@example.com'),('Jane Smith','jane@example.com'),('Bob Wilson','bob@example.com');`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

type user struct {
	ID      int       `json:"id"`
	Name    string    `json:"name"`
	Email   string    `json:"email"`
	Created time.Time `json:"created_at"`
}

func getUsers(ctx context.Context, db *sql.DB) ([]user, error) {
	var users []user
	err := gv.TraceFunc(ctx, "getUsers", func(child context.Context) error {
		rows, err := db.QueryContext(child, "SELECT id, name, email, created_at FROM users")
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var u user
			if err := rows.Scan(&u.ID, &u.Name, &u.Email, &u.Created); err != nil {
				return err
			}
			users = append(users, u)
		}
		return rows.Err()
	})
	return users, err
}

// A real RoundTrip with no network access.
type fixture struct{}

func (fixture) RoundTrip(req *http.Request) (*http.Response, error) {
	select {
	case <-req.Context().Done():
		return nil, req.Context().Err()
	case <-time.After(250 * time.Millisecond):
		return &http.Response{Request: req, StatusCode: 200, Header: make(http.Header), Body: http.NoBody}, nil
	}
}

func app(db *sql.DB) http.Handler {
	mux := http.NewServeMux()
	handle := func(route, name string, fn http.HandlerFunc) {
		mux.Handle(route, gv.TraceHandler(name, fn))
	}
	handle("/", "home", func(w http.ResponseWriter, r *http.Request) {
		gv.Event(r.Context(), "Processing request")
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"message": "Welcome to GoVisual Tracing Example", "timestamp": time.Now()})
	})
	handle("/api/users", "listUsers", func(w http.ResponseWriter, r *http.Request) {
		users, err := getUsers(r.Context(), db)
		if err != nil {
			http.Error(w, "Database error", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"users": users, "count": len(users)})
	})
	handle("/api/slow", "slowOperation", func(w http.ResponseWriter, r *http.Request) {
		for _, step := range []struct {
			name string
			ms   int
		}{{"validate", 50}, {"process", 100}, {"format", 30}} {
			err := gv.TraceFunc(r.Context(), step.name, func(ctx context.Context) error {
				select {
				case <-ctx.Done():
					return ctx.Err()
				case <-time.After(time.Duration(step.ms) * time.Millisecond):
					return nil
				}
			})
			if err != nil {
				return
			}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"message": "Slow operation completed", "duration": "180ms"})
	})
	client := &http.Client{Transport: gv.WrapTransport(fixture{})}
	handle("/api/external", "external", func(w http.ResponseWriter, r *http.Request) {
		req, err := http.NewRequestWithContext(r.Context(), "GET", "https://api.example.com/data", nil)
		if err != nil {
			http.Error(w, "invalid URL", 500)
			return
		}
		res, err := client.Do(req)
		if err != nil {
			http.Error(w, "fixture failed", 502)
			return
		}
		res.Body.Close()
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]string{"message": "External data fetched", "source": "api.example.com"})
	})
	auth := gv.TraceMiddleware("authorize", authMiddleware)
	logging := gv.TraceMiddleware("log", loggingMiddleware)
	return gv.Wrap(logging(auth(mux)), gv.WithProfiling(true), gv.WithProfileThreshold(time.Millisecond),
		gv.WithRequestBodyLogging(true), gv.WithResponseBodyLogging(true))
}

func main() {
	db, err := newDatabase()
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()
	fmt.Println("Visit http://127.0.0.1:8090/api/users and http://127.0.0.1:8090/api/users?blocked=1")
	fmt.Println("Open http://127.0.0.1:8090/__viz/#flame and select Timeline")
	if err := http.ListenAndServe("127.0.0.1:8090", app(db)); err != nil {
		log.Print(err)
	}
}
