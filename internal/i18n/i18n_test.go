package i18n

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalize(t *testing.T) {
	for in, want := range map[string]string{
		"tr": "tr", "tr_TR.UTF-8": "tr", "tr-TR": "tr", "TR": "tr", "en": "en", "en_US.UTF-8": "en",
		"en-GB": "en", "de_DE": "", "": "", "trk": "", "turkish": "",
	} {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestChoiceOrder(t *testing.T) {
	home := t.TempDir()
	t.Setenv("AUTODPI_HOME", home)
	cfg := filepath.Join(home, "config.json")

	t.Setenv("AUTODPI_LANG", "")
	if err := os.WriteFile(cfg, []byte(`{"language":"tr"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	Reload()
	if !Turkish() || T("a", "b") != "a" || Lang() != "tr" {
		t.Fatal("config.json language tr not used")
	}

	t.Setenv("AUTODPI_LANG", "en_US.UTF-8") // the environment wins over the file
	Reload()
	if Turkish() || T("a", "b") != "b" {
		t.Fatal("AUTODPI_LANG not used")
	}

	t.Setenv("AUTODPI_LANG", "")
	if err := os.WriteFile(cfg, []byte(`{"language":"en"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	Reload()
	if Turkish() {
		t.Fatal("config.json language en not used")
	}
	Reload()
}

// A settings file caught in the middle of a save (or unreadable) keeps the
// language chosen before: falling back to the system's made an open window
// switch language and back.
func TestUnreadableSettingsKeepTheChoice(t *testing.T) {
	home := t.TempDir()
	t.Setenv("AUTODPI_HOME", home)
	t.Setenv("AUTODPI_LANG", "")
	cfg := filepath.Join(home, "config.json")
	want := System() != "tr" // the language the system does not give
	lang := map[bool]string{true: "tr", false: "en"}[want]
	if err := os.WriteFile(cfg, []byte(`{"language":"`+lang+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	Reload()
	if Turkish() != want {
		t.Fatal("config.json language not used")
	}
	if err := os.WriteFile(cfg, []byte(`{"langu`), 0o644); err != nil { // half written
		t.Fatal(err)
	}
	Reload()
	if Turkish() != want {
		t.Fatal("a half-written file switched the language")
	}
	if err := os.Remove(cfg); err != nil {
		t.Fatal(err)
	}
	Reload()
	if Turkish() != (System() == "tr") {
		t.Fatal("no file: the system's language")
	}
	Reload()
}
