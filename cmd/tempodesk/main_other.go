//go:build !windows

package main

import (
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"

	"tempodesk"
	"tempodesk/internal/server"
	"tempodesk/internal/store"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "5173"
	}
	st := store.New(store.DefaultDataDir())
	distSub, err := fs.Sub(tempodesk.DistFS, "dist")
	if err != nil {
		log.Fatalf("embed dist: %v", err)
	}
	srv := server.New(st, distSub, server.Callbacks{
		OnNotify: func(title, body string) {
			log.Printf("[NOTIFY] %s: %s", title, body)
		},
	})
	addr := "127.0.0.1:" + port
	fmt.Printf("TempoDesk server running at http://%s/\n", addr)
	log.Fatal(http.ListenAndServe(addr, srv.Handler()))
}
