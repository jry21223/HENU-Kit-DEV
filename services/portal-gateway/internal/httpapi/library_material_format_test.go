package httpapi

import (
	"testing"

	"henukit.dev/portal-gateway/internal/librarydownload"
)

func TestExtractFileFormatAndBrowserMaterial(t *testing.T) {
	cases := []struct {
		fileName string
		want     string
	}{
		{"比较文学_复习讲义.PDF", "pdf"},
		{"slides/第3章.pptx", "pptx"},
		{"homework.docx", "docx"},
		{"noext", ""},
		{".hidden", ""},
		{"trailing.", ""},
		{"weird.tar.gz!", ""},
	}
	for _, tc := range cases {
		if got := extractFileFormat(tc.fileName); got != tc.want {
			t.Errorf("extractFileFormat(%q) = %q, want %q", tc.fileName, got, tc.want)
		}
	}

	mapped := toBrowserLibraryMaterial(librarydownload.PublicMaterial{
		ID:                "mat-1",
		Type:              "handout",
		Subject:           "比较文学",
		Title:             "5·比较文学大纲",
		FileName:          "5_比较文学大纲.pdf",
		FileSize:          55808,
		Downloads:         1,
		DownloadAvailable: true,
		CoverURL:          "https://henukit.oss-cn-beijing.aliyuncs.com/covers/abc123.webp",
	})
	if mapped.FileFormat != "pdf" {
		t.Fatalf("toBrowserLibraryMaterial.FileFormat = %q, want %q", mapped.FileFormat, "pdf")
	}
	if mapped.CoverURL != "/api/v1/library/materials/mat-1/cover" {
		t.Fatalf("toBrowserLibraryMaterial.CoverURL = %q, want same-origin proxy path", mapped.CoverURL)
	}
	if got := browserCoverURL("mat-1", "https://cdn.henukit.cn/covers/abc123.webp"); got != "https://cdn.henukit.cn/covers/abc123.webp" {
		t.Fatalf("browserCoverURL(external https) = %q", got)
	}
	if got := browserCoverURL("mat-1", "javascript:alert(1)"); got != "" {
		t.Fatalf("browserCoverURL allowed unsafe scheme: %q", got)
	}
	if got := browserCoverURL("mat-1", "http://insecure.example/a.png"); got != "" {
		t.Fatalf("browserCoverURL allowed http scheme: %q", got)
	}
}
