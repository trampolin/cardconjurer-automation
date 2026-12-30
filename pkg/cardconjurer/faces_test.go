package cardconjurer

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
)

func TestSelectFaceOption(t *testing.T) {
	dfc := []importOption{
		{"Lightning Bolt (M10 #146)", "0"},
		{"Delver of Secrets (ISD #51)", "10"},
		{"Insectile Aberration (ISD #51)", "11"},
		{"Delver of Secrets (SOI #1)", "12"},
	}
	split := []importOption{
		{"Fire (APC #128)", "20"},
		{"Ice (APC #128)", "21"},
	}
	flavor := []importOption{
		{"Délvèr (Delver of Secrets) (ISD #51)", "30"},
		{"Insectile Aberration (Larva) (ISD #51)", "31"},
	}
	flavor2 := []importOption{
		{"Delver of Secrets (Larva) (ISD #51)", "40"},
		{"Larva (Insectile Aberration) (ISD #51)", "41"},
	}
	// names that match neither face: positional fallback
	odd := []importOption{
		{"Something (ABC #1)", "50"},
		{"Else (ABC #1)", "51"},
	}
	three := append(append([]importOption{}, odd...), importOption{"Third (ABC #1)", "52"})
	same := []importOption{
		{"Twin (ABC #2)", "60"},
		{"Twin (ABC #2)", "61"},
	}
	single := []importOption{{"Lightning Bolt (M10 #146)", "0"}, {"Lightning Bolt (2XM #117)", "1"}}

	tests := []struct {
		name      string
		opts      []importOption
		set, num  string
		face      string
		back      bool
		want      string
		wantErr   bool
		notFound  bool
		errSubstr string
	}{
		{"single faced front", single, "m10", "146", "Lightning Bolt", false, "0", false, false, ""},
		{"dfc front", dfc, "isd", "51", "Delver of Secrets", false, "10", false, false, ""},
		{"dfc back", dfc, "isd", "51", "Insectile Aberration", true, "11", false, false, ""},
		{"other printing of the front name", dfc, "soi", "1", "Delver of Secrets", false, "12", false, false, ""},
		{"case insensitive", dfc, "ISD", "51", "insectile aberration", true, "11", false, false, ""},
		{"split front", split, "apc", "128", "Fire", false, "20", false, false, ""},
		{"printed name variant front", flavor, "isd", "51", "Delver of Secrets", false, "30", false, false, ""},
		{"flavor name variant back", flavor, "isd", "51", "Insectile Aberration", true, "31", false, false, ""},
		{"flavor suffix front", flavor2, "isd", "51", "Delver of Secrets", false, "40", false, false, ""},
		{"flavor suffix back", flavor2, "isd", "51", "Insectile Aberration", true, "41", false, false, ""},
		{"front fallback to first", odd, "abc", "1", "Missing", false, "50", false, false, ""},
		{"back fallback to second of two", odd, "abc", "1", "Missing", true, "51", false, false, ""},
		{"back ambiguous with three", three, "abc", "1", "Missing", true, "", true, false, "cannot choose among 3"},
		{"back with one option", single[:1], "m10", "146", "Other", true, "", true, false, "cannot choose among 1"},
		{"identical face names: front", same, "abc", "2", "Twin", false, "60", false, false, ""},
		{"identical face names: back", same, "abc", "2", "Twin", true, "61", false, false, ""},
		{"printing missing", dfc, "xyz", "9", "Delver of Secrets", false, "", true, true, "ISD #51"},
		{"no options", nil, "isd", "51", "Delver of Secrets", false, "", true, true, "none"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := selectFaceOption(tc.opts, tc.set, tc.num, tc.face, tc.back)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if tc.notFound && !errors.Is(err, ErrPrintingNotFound) {
				t.Errorf("err = %v, want ErrPrintingNotFound", err)
			}
			if !tc.notFound && errors.Is(err, ErrPrintingNotFound) {
				t.Errorf("unexpected ErrPrintingNotFound: %v", err)
			}
			if tc.errSubstr != "" && (err == nil || !strings.Contains(err.Error(), tc.errSubstr)) {
				t.Errorf("err = %v, want substring %q", err, tc.errSubstr)
			}
			if got != tc.want {
				t.Errorf("value = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestOptionName(t *testing.T) {
	tests := map[string]string{
		"Delver of Secrets (ISD #51)":           "Delver of Secrets",
		"  Fire   (Ice) (MH2  #  290 ) ":        "Fire   (Ice)",
		"Plains (Basic Land)":                   "Plains (Basic Land)",
		"Larva (Insectile Aberration) (ISD #1)": "Larva (Insectile Aberration)",
	}
	for in, want := range tests {
		if got := optionName(in); got != want {
			t.Errorf("optionName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestImportLayoutJSIsSafe(t *testing.T) {
	js := importLayoutJS(`1"; alert(1); "`)
	if !strings.Contains(js, `typeof scryfallCard !== 'undefined'`) {
		t.Error("scryfallCard must be read defensively")
	}
	if !strings.Contains(js, `Number("1\"; alert(1); \"")`) {
		t.Errorf("value must be a JS string literal:\n%s", js)
	}
}

func TestPlanCard(t *testing.T) {
	tests := []struct {
		name                           string
		skip, hasBack, frontEx, backEx bool
		want                           cardPlan
	}{
		{"single, no skip", false, false, true, false, cardPlan{RenderFront: true}},
		{"single, skip, missing", true, false, false, false, cardPlan{RenderFront: true}},
		{"single, skip, exists", true, false, true, false, cardPlan{Done: true}},
		{"dfc, no skip", false, true, true, true, cardPlan{RenderFront: true, NeedLayout: true, RenderBack: true}},
		{"dfc, skip, nothing exists", true, true, false, false, cardPlan{RenderFront: true, NeedLayout: true, RenderBack: true}},
		{"dfc, skip, both exist", true, true, true, true, cardPlan{Done: true, HasBack: true}},
		{"dfc, skip, only front exists", true, true, true, false, cardPlan{NeedLayout: true, RenderBack: true}},
		{"dfc, skip, only back exists", true, true, false, true, cardPlan{RenderFront: true, NeedLayout: true}},
		{"dfc, no skip ignores existing files", false, true, true, true, cardPlan{RenderFront: true, NeedLayout: true, RenderBack: true}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := planCard(tc.skip, tc.hasBack, tc.frontEx, tc.backEx); got != tc.want {
				t.Errorf("planCard = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestPlanCardBothFilesExistNeedsNoImport(t *testing.T) {
	p := planCard(true, true, true, true)
	if !p.Done || !p.HasBack || p.RenderFront || p.RenderBack || p.NeedLayout {
		t.Errorf("both files present must be a done card with back and no browser work: %+v", p)
	}
	// Without skip-existing the files are ignored.
	if p := planCard(false, true, true, true); p.Done || !p.RenderFront || !p.RenderBack {
		t.Errorf("no skip: %+v", p)
	}
}

func TestArtworkPath(t *testing.T) {
	if got := artworkPath("", "Island"); got != "" {
		t.Errorf("empty folder: %q", got)
	}
	if got, want := artworkPath("art", "Insectile Aberration"), filepath.Join("art", "Insectile Aberration.png"); got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestImportSearchName(t *testing.T) {
	tests := []struct{ front, back, want string }{
		{"Lightning Bolt", "", "Lightning Bolt"},
		{"Fire", "Ice", "Fire // Ice"},
		{"Delver of Secrets", "Insectile Aberration", "Delver of Secrets // Insectile Aberration"},
		{"Island", "  ", "Island"},
	}
	for _, tc := range tests {
		if got := importSearchName(tc.front, tc.back); got != tc.want {
			t.Errorf("importSearchName(%q,%q) = %q, want %q", tc.front, tc.back, got, tc.want)
		}
	}
}

func TestFaceTargetPath(t *testing.T) {
	out := t.TempDir()
	cfg := &Config{ProjectName: "deck", OutputCardsFolder: out}
	var card common.CardInfo = &decklist_parser.Card{Count: 1, Name: "Delver of Secrets // Insectile Aberration",
		NameFront: "Delver of Secrets", NameBack: "Insectile Aberration", Set: "isd", CollectorNumber: "51"}

	if got, want := faceTargetPath(cfg, card, frontFace(card)), filepath.Join(out, "deck_delver_of_secrets_isd_51.png"); got != want {
		t.Errorf("front = %q, want %q", got, want)
	}
	if got, want := faceTargetPath(cfg, card, backFace(card)), filepath.Join(out, "deck_insectile_aberration_isd_51.png"); got != want {
		t.Errorf("back = %q, want %q", got, want)
	}
	if backFace(card).Name != "Insectile Aberration" || !backFace(card).Back || frontFace(card).Back {
		t.Errorf("unexpected faces: %+v %+v", frontFace(card), backFace(card))
	}

	// faceFileExists drives the skip decision per face.
	w := newWorker(1, zap.NewNop().Sugar(), cfg)
	back := faceTargetPath(cfg, card, backFace(card))
	if ok, err := w.faceFileExists(back); err != nil || ok {
		t.Fatalf("before: ok=%v err=%v", ok, err)
	}
	if err := os.WriteFile(back, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ok, err := w.faceFileExists(back); err != nil || !ok {
		t.Fatalf("after: ok=%v err=%v", ok, err)
	}
	if ok, _ := w.checkIfCardAlreadyExistsInTargetFolder(card); ok {
		t.Error("back file must not count as front file")
	}
}
