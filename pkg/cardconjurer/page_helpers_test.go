package cardconjurer

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestImportSearchNameThreePlusFaces(t *testing.T) {
	got := importSearchName("Who", "What // When // Where // Why")
	if want := "Who // What // When // Where // Why"; got != want {
		t.Errorf("importSearchName = %q, want %q", got, want)
	}
}

func TestSelectFaceOptionPrintingMatch(t *testing.T) {
	opts := []importOption{
		{"Lightning Bolt (M10 #146)", "0"},
		{"Lightning Bolt (2XM #117)", "1"},
		{"Delver of Secrets // Insectile Aberration (ISD #51)", "2"},
		{"  Fire   (Ice) (MH2  #  290 ) ", "3"},
		{"Plains (Basic Land)", "4"},
	}
	tests := []struct {
		name, set, num string
		opts           []importOption
		want           string
		ok             bool
	}{
		{"exact", "M10", "146", opts, "0", true},
		{"lowercase set", "2xm", "117", opts, "1", true},
		{"whitespace in input", " m10 ", " 146 ", opts, "0", true},
		{"double faced", "isd", "51", opts, "2", true},
		{"extra whitespace in option", "mh2", "290", opts, "3", true},
		{"same set other collector", "m10", "147", opts, "", false},
		{"missing set", "lea", "161", opts, "", false},
		{"no printing suffix", "basic land", "", opts, "", false},
		{"empty options", "m10", "146", nil, "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := selectFaceOption(tc.opts, tc.set, tc.num, "", false)
			ok := err == nil
			if ok == false && !errors.Is(err, ErrPrintingNotFound) {
				t.Fatalf("unexpected error type: %v", err)
			}
			if got != tc.want || ok != tc.ok {
				t.Fatalf("got (%q,%v), want (%q,%v)", got, ok, tc.want, tc.ok)
			}
		})
	}
}

func TestDescribePrintings(t *testing.T) {
	if got := describePrintings(nil, 5); got != "none" {
		t.Fatalf("got %q", got)
	}
	var opts []importOption
	for _, s := range []string{"A (X #1)", "B  (X #2)", "C (X #3)"} {
		opts = append(opts, importOption{Text: s})
	}
	if got := describePrintings(opts, 2); got != "A (X #1); B (X #2); ... (1 more)" {
		t.Fatalf("got %q", got)
	}
}

func TestScriptsDoNotEmbedDataURL(t *testing.T) {
	scripts := map[string]string{"snapshot": canvasSnapshotJS, "changed": canvasChangedJS, "stable": canvasStableScript(canvasQuietPeriod), "reset": canvasResetJS, "cleanup": canvasCleanupJS}
	for name, js := range scripts {
		if strings.Contains(js, "data:") || strings.Contains(js, "toDataURL") {
			t.Errorf("%s script uses a data URL", name)
		}
	}
	if !strings.Contains(canvasChangedJS, "__ccBefore") {
		t.Error("poll script must compare against the in-page snapshot")
	}
	if !strings.Contains(canvasSnapshotJS, "getImageData") {
		t.Error("snapshot must fingerprint in the page")
	}
}

func TestCanvasStableScript(t *testing.T) {
	js := canvasStableScript(1234 * time.Millisecond)
	for _, want := range []string{">= 1234", "typeof art !== 'undefined'", "HTMLImageElement", ".complete", "getImageData"} {
		if !strings.Contains(js, want) {
			t.Errorf("missing %q in %s", want, js)
		}
	}
	if strings.Contains(js, "window.art") {
		t.Errorf("script must not use window.art: %s", js)
	}
	if strings.Contains(js, "toDataURL") || strings.Contains(js, "data:") {
		t.Error("stable script must not use data URLs")
	}
}

func TestRequireImportChange(t *testing.T) {
	tests := []struct {
		current, want string
		req           bool
	}{
		{"0", "0", false},
		{"0", "3", true},
		{"", "0", true},
	}
	for _, tc := range tests {
		if got := requireImportChange(tc.current, tc.want); got != tc.req {
			t.Errorf("(%q,%q): got %v, want %v", tc.current, tc.want, got, tc.req)
		}
	}
}

func TestSelectImportOptionJS(t *testing.T) {
	js := selectImportOptionJS("7")
	for _, want := range []string{`"7"`, "dispatchEvent", "'change'", "#import-index"} {
		if !strings.Contains(js, want) {
			t.Errorf("missing %q in %s", want, js)
		}
	}
}
