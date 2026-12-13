package main

import (
	"bytes"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	library "henukit.dev/library"
)

func TestReadBundleAcceptsOnlyOneRegularStrictJSONDocument(t *testing.T) {
	bundle := library.PublicReleaseActivation{
		Version:      1,
		ReleaseID:    strings.Repeat("a", 40) + "-" + strings.Repeat("b", 16),
		ManifestJSON: []byte(`{"version":1,"subjects":[]}`), SealedReceiptJSON: []byte(`{"version":1}`),
		Derived: library.PublicReleaseDerivedArtifacts{ReleaseID: strings.Repeat("a", 40) + "-" + strings.Repeat("b", 16), SlidesSHA256: strings.Repeat("c", 64), IndexSHA256: strings.Repeat("d", 64)},
		Objects: []library.PublicReleaseObject{},
	}
	encoded, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	directory := t.TempDir()
	valid := filepath.Join(directory, "bundle.json")
	if err := os.WriteFile(valid, encoded, 0o600); err != nil {
		t.Fatal(err)
	}
	actual, err := readBundle(valid)
	if err != nil || actual.ReleaseID != bundle.ReleaseID {
		t.Fatalf("readBundle() = %#v, %v", actual, err)
	}

	unknown := filepath.Join(directory, "unknown.json")
	if err := os.WriteFile(unknown, append(encoded[:len(encoded)-1], []byte(`,"endpoint":"internal"}`)...), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readBundle(unknown); err == nil {
		t.Fatal("bundle reader accepted an unknown field")
	}

	trailing := filepath.Join(directory, "trailing.json")
	if err := os.WriteFile(trailing, append(encoded, []byte(` {}`)...), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := readBundle(trailing); err == nil {
		t.Fatal("bundle reader accepted trailing JSON")
	}

	symlink := filepath.Join(directory, "bundle-link.json")
	if err := os.Symlink(valid, symlink); err != nil {
		t.Fatal(err)
	}
	if _, err := readBundle(symlink); err == nil {
		t.Fatal("bundle reader followed a symlink")
	}
}

func clearUnsupportedEnvironment(t *testing.T) {
	t.Helper()
	for _, candidate := range []string{
		"ALIBABA_CLOUD_ACCESS_KEY_ID", "ALIBABA_CLOUD_ACCESS_KEY_SECRET", "ALIBABA_CLOUD_SECURITY_TOKEN",
		"LIBRARY_OSS_BUCKET", "LIBRARY_OSS_REGION", "LIBRARY_OSS_INTERNAL_ENDPOINT", "LIBRARY_OSS_PUBLIC_ENDPOINT",
		"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "all_proxy", "no_proxy",
	} {
		t.Setenv(candidate, "")
	}
}

func closedTCPAddr(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	_ = listener.Close()
	return addr
}

func TestUnsupportedEnvironmentRejectsCredentialAuthorityAndProxyOverrides(t *testing.T) {
	for _, name := range []string{"ALIBABA_CLOUD_ACCESS_KEY_ID", "LIBRARY_OSS_INTERNAL_ENDPOINT", "HTTPS_PROXY", "all_proxy"} {
		t.Run(name, func(t *testing.T) {
			clearUnsupportedEnvironment(t)
			t.Setenv(name, "attacker-controlled")
			if actual := unsupportedEnvironment(); actual != name {
				t.Fatalf("unsupportedEnvironment()=%q, want %q", actual, name)
			}
		})
	}
}

func TestCheckDBModeFailsFastWhenDatabasePortIsUnreachable(t *testing.T) {
	clearUnsupportedEnvironment(t)
	closedAddr := closedTCPAddr(t)
	t.Setenv("LIBRARY_DATABASE_URL", "postgres://library:secret@"+closedAddr+"/library?sslmode=disable")
	t.Setenv("LIBRARY_OSS_ECS_RAM_ROLE", "")

	var stdout bytes.Buffer
	err := run([]string{"--check-db"}, &stdout)
	if err == nil {
		t.Fatal("run(--check-db) succeeded against a closed port, want error")
	}
	if err.Error() != "Library activation database is unavailable" {
		t.Fatalf("run(--check-db) error = %q, want %q", err.Error(), "Library activation database is unavailable")
	}
	if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), closedAddr) {
		t.Fatalf("run(--check-db) leaked connection details: %q", err.Error())
	}
}

func TestCheckDBModeRejectsMissingDatabaseURLAndExtraArgs(t *testing.T) {
	clearUnsupportedEnvironment(t)
	t.Setenv("LIBRARY_DATABASE_URL", "")

	var stdout bytes.Buffer
	if err := run([]string{"--check-db"}, &stdout); err == nil || err.Error() != "Library activation configuration is incomplete" {
		t.Fatalf("run(--check-db) without LIBRARY_DATABASE_URL = %v, want incomplete configuration error", err)
	}
	if err := run([]string{"--check-db", "extra"}, &stdout); err == nil || !strings.HasPrefix(err.Error(), "usage: ") {
		t.Fatalf("run(--check-db extra) = %v, want usage error", err)
	}
}

func TestBundleModeFailsFastWhenDatabasePortIsUnreachable(t *testing.T) {
	clearUnsupportedEnvironment(t)
	closedAddr := closedTCPAddr(t)

	bundle := library.PublicReleaseActivation{
		Version:           1,
		ReleaseID:         strings.Repeat("a", 40) + "-" + strings.Repeat("b", 16),
		ManifestJSON:      []byte(`{"version":1,"subjects":[]}`),
		SealedReceiptJSON: []byte(`{"version":1}`),
		Derived: library.PublicReleaseDerivedArtifacts{
			ReleaseID:    strings.Repeat("a", 40) + "-" + strings.Repeat("b", 16),
			SlidesSHA256: strings.Repeat("c", 64),
			IndexSHA256:  strings.Repeat("d", 64),
		},
		Objects: []library.PublicReleaseObject{},
	}
	encoded, err := json.Marshal(bundle)
	if err != nil {
		t.Fatal(err)
	}
	bundlePath := filepath.Join(t.TempDir(), "bundle.json")
	if err := os.WriteFile(bundlePath, encoded, 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("LIBRARY_DATABASE_URL", "postgres://library:secret@"+closedAddr+"/library?sslmode=disable")
	t.Setenv("LIBRARY_OSS_ECS_RAM_ROLE", "henukit-oss-runtime")

	var stdout bytes.Buffer
	err = run([]string{"--bundle", bundlePath}, &stdout)
	if err == nil {
		t.Fatal("run(--bundle) succeeded against a closed port, want error")
	}
	if err.Error() != "Library activation database is unavailable" {
		t.Fatalf("run(--bundle) error = %q, want %q", err.Error(), "Library activation database is unavailable")
	}
}
