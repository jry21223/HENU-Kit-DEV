package budget

import (
	"os"
	"testing"
)

func TestBankOutage(t *testing.T) {
	lab := newLab(t)
	if got := lab.check(t.Context()); !got.Home || !got.Bank || !got.Practice {
		t.Fatalf("baseline %+v", got)
	}
	restore := lab.unpublish(t)
	got := lab.check(t.Context())
	if !got.Home || got.Bank || got.Practice || got.Alarm != "quizcraft" {
		t.Fatalf("injected %+v", got)
	}
	restore()
	if got := lab.check(t.Context()); !got.Home || !got.Bank || !got.Practice || got.Alarm != "" {
		t.Fatalf("recovery %+v", got)
	}
}

func TestCoreSession(t *testing.T) {
	l := newLab(t)
	login := l.account(t)
	if !login(t.Context()) {
		t.Fatal("no confirmed core session")
	}
}

func TestDownloadNeedsOriginal(t *testing.T) {
	l := newLab(t)
	d := l.library(t)
	if !d.download(t.Context()) {
		t.Fatal("grant and original required")
	}
	if err := os.Truncate(d.file, 1); err != nil {
		t.Fatal(err)
	}
	if d.download(t.Context()) {
		t.Fatal("accepted truncated original")
	}
}

func TestWholeBatch(t *testing.T) {
	l := newLab(t)
	b := l.materials(t)
	stat, err := b.run(t.Context(), 1)
	must(t, err)
	if stat.Objects != 8 || stat.Read != 8*assetBytes*3 || stat.Written != 8*assetBytes*2 {
		t.Fatalf("%+v", stat)
	}
	if _, err = b.run(t.Context(), 1); err == nil {
		t.Fatal("replay counted as new work")
	}
}

func TestHomeFixtureBound(t *testing.T) {
	if _, err := readHome("/dev/null"); err == nil {
		t.Error("accepted device")
	}
	f, err := os.CreateTemp(t.TempDir(), "html")
	must(t, err)
	defer f.Close()
	_, err = f.WriteString("<main>")
	must(t, err)
	must(t, f.Truncate((2<<20)+1))
	if _, err = readHome(f.Name()); err == nil {
		t.Error("accepted oversized fixture")
	}
}
