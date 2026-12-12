package main

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func TestIsolatedStdio(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	b := newBridge(listener.Addr().String(), func(target string) error {
		_, err := fmt.Fprintln(os.Stderr, target)
		return err
	})
	go http.Serve(listener, b)
	_ = b.server().Run(context.Background(), &mcp.StdioTransport{})
}
