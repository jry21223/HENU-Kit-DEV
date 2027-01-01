package librarydownload

import (
	"testing"
	"time"
)

func TestParseByteRange(t *testing.T) {
	cases := []struct {
		name      string
		header    string
		total     int64
		wantRange bool
		wantStart int64
		wantEnd   int64
		wantErr   bool
	}{
		{"empty", "", 1000, false, 0, 999, false},
		{"explicit slice", "bytes=0-99", 1000, true, 0, 99, false},
		{"open end", "bytes=500-", 1000, true, 500, 999, false},
		{"end clamped to size", "bytes=900-5000", 1000, true, 900, 999, false},
		{"suffix", "bytes=-128", 1000, true, 872, 999, false},
		{"suffix larger than file", "bytes=-5000", 1000, true, 0, 999, false},
		{"multi-range rejected", "bytes=0-10, 20-30", 1000, false, 0, 0, true},
		{"out of bounds start", "bytes=1000-1005", 1000, false, 0, 0, true},
		{"inverted", "bytes=500-100", 1000, false, 0, 0, true},
		{"bad unit", "items=0-10", 1000, false, 0, 0, true},
		{"zero suffix", "bytes=-0", 1000, false, 0, 0, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseByteRange(tc.header, tc.total)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %+v", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got.HasRange != tc.wantRange || got.Start != tc.wantStart || got.End != tc.wantEnd {
				t.Fatalf("got %+v, want has=%v [%d-%d]", got, tc.wantRange, tc.wantStart, tc.wantEnd)
			}
		})
	}
}

func TestValidatePreviewLocationRejectsSSRFAndBadPaths(t *testing.T) {
	now := time.Unix(1700000000, 0).UTC()
	exp := now.Add(55 * time.Second)
	validQuery := "versionId=v1&response-cache-control=private%2C+no-store&response-content-disposition=inline%3B+filename%3Dnotes.pdf&x-oss-signature-version=OSS4-HMAC-SHA256&x-oss-signature=sig&x-oss-security-token=tok&x-oss-credential=cred&x-oss-date=20231114T221320Z&x-oss-expires=55"

	validURL := "https://" + PublicOSSHost + "/releases/r1/receipts/rc1/objects/sha/notes.pdf?" + validQuery
	if _, err := validatePreviewLocation(validURL, exp, now); err != nil {
		t.Fatalf("expected valid preview URL, got %v", err)
	}

	invalid := []string{
		"https://evil.example/releases/r1/notes.pdf?" + validQuery,
		"http://" + PublicOSSHost + "/releases/r1/notes.pdf?" + validQuery,
		"https://" + PublicOSSHost + "/submissions/pending/1/notes.pdf?" + validQuery,
		"https://" + PublicOSSHost + "/releases/r1/../secret/notes.pdf?" + validQuery,
		"https://" + PublicOSSHost + "/covers/abc.webp?" + validQuery,
		// attachment instead of inline
		"https://" + PublicOSSHost + "/releases/r1/notes.pdf?versionId=v1&response-cache-control=private%2C+no-store&response-content-disposition=attachment%3B+filename%3Dnotes.pdf&x-oss-signature-version=OSS4-HMAC-SHA256&x-oss-signature=sig&x-oss-security-token=tok&x-oss-credential=cred&x-oss-date=20231114T221320Z&x-oss-expires=55",
		// HTML filename inside inline disposition
		"https://" + PublicOSSHost + "/releases/r1/evil.html?versionId=v1&response-cache-control=private%2C+no-store&response-content-disposition=inline%3B+filename%3Devil.html&x-oss-signature-version=OSS4-HMAC-SHA256&x-oss-signature=sig&x-oss-security-token=tok&x-oss-credential=cred&x-oss-date=20231114T221320Z&x-oss-expires=55",
	}
	for _, raw := range invalid {
		if _, err := validatePreviewLocation(raw, exp, now); err == nil {
			t.Fatalf("expected %q to be rejected", raw)
		}
	}
}
