package materialsoss

import (
	"os"
	"testing"
)

func TestPublisherCredentials(t *testing.T) {
	const endpoint = "https://oss-cn-beijing.aliyuncs.com"
	key := t.TempDir() + "/key"
	if err := os.WriteFile(key, []byte("fixture\nsecret\n"), 0400); err != nil {
		t.Fatal(err)
	}
	link := key + ".link"
	if err := os.Symlink(key, link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		host, role, file string
		valid            bool
	}{
		{endpoint, "", key, true},
		{"https://oss-cn-beijing-internal.aliyuncs.com", "fixture-role", "", true},
		{endpoint, "", "", false},
		{endpoint, "fixture-role", link, false},
		{endpoint, "fixture-role", key + ".missing", false},
		{endpoint + ".invalid", "", key, false},
	} {
		if _, err := NewAliyunStore("henukit", "cn-beijing", tc.host, tc.role, tc.file); (err == nil) != tc.valid {
			t.Errorf("unexpected result for %v: %v", tc, err)
		}
	}
	if err := os.Chmod(key, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewAliyunStore("henukit", "cn-beijing", endpoint, "", key); err == nil {
		t.Fatal("accepted writable key")
	}
}
