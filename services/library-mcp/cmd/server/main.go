package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"henukit.dev/library-mcp/internal/libraryclient"
	mcp "henukit.dev/library-mcp/internal/mcp"
)

func main() {
	accessToken := strings.TrimSpace(os.Getenv("LIBRARY_MCP_ACCESS_TOKEN"))
	if accessToken == "" {
		log.Fatal("LIBRARY_MCP_ACCESS_TOKEN is required (fail closed)")
	}
	libraryURL := strings.TrimSpace(os.Getenv("LIBRARY_URL"))
	if libraryURL == "" {
		libraryURL = "http://library:8095"
	}
	publicBaseURL := strings.TrimSpace(os.Getenv("LIBRARY_PUBLIC_BASE_URL"))
	if publicBaseURL == "" {
		publicBaseURL = "https://henukit.cn"
	}
	client, err := libraryclient.NewClient(
		libraryURL,
		publicBaseURL,
		os.Getenv("LIBRARY_DOWNLOAD_CLIENT_ID"),
		os.Getenv("LIBRARY_DOWNLOAD_SECRET"),
		os.Getenv("LIBRARY_DOWNLOAD_KEY_ID"),
		30*time.Second,
	)
	if err != nil {
		log.Fatal(err)
	}
	handler, err := mcp.NewHandler(mcp.Options{Client: client, AccessToken: accessToken})
	if err != nil {
		log.Fatal(err)
	}
	address := strings.TrimSpace(os.Getenv("LIBRARY_MCP_ADDR"))
	if address == "" {
		address = ":8101"
	}
	server := &http.Server{
		Addr:              address,
		Handler:           handler.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	log.Printf("Library read-only MCP server listening on %s", address)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
