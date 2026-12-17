package main

import (
	"log"
	"net/http"
	"os"

	"quotes/internal/store"
	"quotes/internal/web"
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

	srv, err := web.New(st)
	if err != nil {
		log.Fatalf("web: %v", err)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	addr := ":" + port
	log.Printf("quotes listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, srv.Routes()))
}
