// quotes: a small family web app to store funny quotes from the kids.
package main

import (
	"log"
	"net/http"
	"os"

	"quotes/internal/store"
)

func main() {
	dbPath := os.Getenv("QUOTES_DB")
	if dbPath == "" {
		dbPath = "quotes.db"
	}
	st, err := store.Open(dbPath)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer st.Close()

	// placeholder handler until the web layer lands (build step 2)
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Write([]byte("quotes — scaffold ok\n"))
	})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	addr := ":" + port
	log.Printf("quotes listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, nil))
}
