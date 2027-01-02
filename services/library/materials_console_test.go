package library

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestConsoleMaterialCursorIsSignedAndCarriesReleaseVersion(t *testing.T) {
	h := &service{keys: map[string]string{
		"old": "old-console-secret-at-least-32-bytes-long",
		"new": "new-console-secret-at-least-32-bytes-long",
	}}
	cursor := consoleMaterialCursor{
		Version:        consoleMaterialCursorVersion,
		ReleaseID:      strings.Repeat("a", 40) + "-" + strings.Repeat("b", 16),
		LastMaterialID: "11111111-1111-4111-8111-111111111111",
	}
	encoded, err := h.encodeConsoleMaterialCursor(cursor)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeConsoleMaterialCursor(encoded, h.keys)
	if err != nil {
		t.Fatal(err)
	}
	if decoded != cursor {
		t.Fatalf("decoded cursor = %+v, want %+v", decoded, cursor)
	}
	if _, err := decodeConsoleMaterialCursor(encoded+"x", h.keys); err == nil {
		t.Fatal("tampered cursor unexpectedly decoded")
	}
	if _, err := decodeConsoleMaterialCursor(encoded, map[string]string{"other": "other-console-secret-at-least-32-bytes-long"}); err == nil {
		t.Fatal("cursor signed with another key unexpectedly decoded")
	}
}

func TestConsoleMaterialCursorRejectsNonCanonicalMaterialID(t *testing.T) {
	h := &service{keys: map[string]string{"active": "active-console-secret-at-least-32-bytes-long"}}
	_, err := h.encodeConsoleMaterialCursor(consoleMaterialCursor{
		Version:        consoleMaterialCursorVersion,
		ReleaseID:      strings.Repeat("a", 40) + "-" + strings.Repeat("b", 16),
		LastMaterialID: uuid.MustParse("11111111-1111-4111-8111-111111111111").String(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.encodeConsoleMaterialCursor(consoleMaterialCursor{
		Version:        consoleMaterialCursorVersion,
		ReleaseID:      strings.Repeat("a", 40) + "-" + strings.Repeat("b", 16),
		LastMaterialID: "not-a-uuid",
	}); err == nil {
		t.Fatal("invalid material id cursor unexpectedly encoded")
	}
}

func TestConsoleMaterialCapabilitiesReuseDownloadAndPreviewChecks(t *testing.T) {
	releaseID := strings.Repeat("a", 40) + "-" + strings.Repeat("b", 16)
	receiptSHA := strings.Repeat("c", 64)
	fileSHA := strings.Repeat("d", 64)
	materialID := uuid.MustParse("22222222-2222-4222-8222-222222222222")
	store := &fakePreviewObjectStore{
		headState: DownloadObjectState{Bytes: 1024, SHA256: fileSHA, Encryption: "AES256", VersionID: "v1"},
		headFound: true,
	}
	h := &service{downloadStore: store}
	item := consoleMaterialSnapshot{
		MaterialID: materialID, ReleaseID: releaseID, ReceiptSHA256: receiptSHA,
		Revision: "v1", SHA256: fileSHA, Status: "published", AccessLevel: "public_free",
		FileName: "lecture.pdf", ByteSize: 1024,
		ObjectKey: "releases/" + releaseID + "/receipts/" + receiptSHA + "/objects/" + fileSHA + "/lecture.pdf",
	}
	preview, download := h.consoleMaterialCapabilities(context.Background(), item)
	if !preview || !download {
		t.Fatalf("capabilities = preview=%v download=%v, want both true", preview, download)
	}
	if store.lastKey == "" || store.lastVersion != "v1" {
		t.Fatalf("capability check did not verify the pinned object revision: key=%q version=%q", store.lastKey, store.lastVersion)
	}
	item.FileName = "lecture.docx"
	preview, download = h.consoleMaterialCapabilities(context.Background(), item)
	if preview || !download {
		t.Fatalf("non-PDF capabilities = preview=%v download=%v, want false/true", preview, download)
	}
	item.AccessLevel = "authenticated"
	preview, download = h.consoleMaterialCapabilities(context.Background(), item)
	if preview || download {
		t.Fatalf("non-public capabilities = preview=%v download=%v, want false/false", preview, download)
	}
}

func TestConsoleMaterialMetadataCapabilitiesDoNotCallOSS(t *testing.T) {
	releaseID := strings.Repeat("a", 40) + "-" + strings.Repeat("b", 16)
	receiptSHA := strings.Repeat("c", 64)
	fileSHA := strings.Repeat("d", 64)
	item := consoleMaterialSnapshot{
		MaterialID: uuid.MustParse("33333333-3333-4333-8333-333333333333"), ReleaseID: releaseID,
		ReceiptSHA256: receiptSHA, Revision: "v1", SHA256: fileSHA, Status: "published", AccessLevel: "public_free",
		FileName: "lecture.pdf", ByteSize: 1024,
		ObjectKey: "releases/" + releaseID + "/receipts/" + receiptSHA + "/objects/" + fileSHA + "/lecture.pdf",
	}
	preview, download := consoleMaterialMetadataCapabilities(item)
	if !preview || !download {
		t.Fatalf("metadata capabilities = preview=%v download=%v, want both true", preview, download)
	}
	if preview, download := consoleMaterialMetadataCapabilities(consoleMaterialSnapshot{
		Status: "withdrawn", AccessLevel: "public_free", Revision: "v1", FileName: "lecture.pdf", ByteSize: 1024,
	}); preview || download {
		t.Fatalf("withdrawn metadata capabilities = preview=%v download=%v, want false/false", preview, download)
	}
}
