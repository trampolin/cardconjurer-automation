package render

import (
	"bytes"
	"errors"
	"image"
	_ "image/png" // registers the PNG decoder for image.DecodeConfig
	"reflect"
	"testing"
)

func TestIsSaga(t *testing.T) {
	tests := []struct {
		typeLine string
		want     bool
	}{
		{"Enchantment \u2014 Saga", true},
		{"Enchantment Creature \u2014 Saga Knight", true},
		{"Enchantment Land \u2014 Urza's Saga", true},
		{"Enchantment", false},
		{"Saga", false}, // no subtype part
		{"Creature \u2014 Sagacious Elf", false},
		{"Enchantment \u2014 Class", false},
		{"", false},
	}
	for _, tc := range tests {
		if got := isSaga(tc.typeLine); got != tc.want {
			t.Errorf("isSaga(%q) = %v, want %v", tc.typeLine, got, tc.want)
		}
	}
}

func TestParseSagaText(t *testing.T) {
	lore := "(As this Saga enters and after your draw step, add a lore counter. Sacrifice after III.)"
	tests := []struct {
		name   string
		oracle string
		want   sagaText
	}{
		{"single and combined", lore + "\nI, II \u2014 Create a Knight.\nIII \u2014 Knights get +2/+1.", sagaText{
			Reminder: []string{lore},
			Chapters: []sagaChapter{
				{[]int{1, 2}, []string{"Create a Knight."}},
				{[]int{3}, []string{"Knights get +2/+1."}},
			}}},
		{"non-contiguous", "(x)\nI, III \u2014 A.\nII, IV \u2014 B.", sagaText{
			Reminder: []string{"(x)"},
			Chapters: []sagaChapter{{[]int{1, 3}, []string{"A."}}, {[]int{2, 4}, []string{"B."}}}}},
		{"six chapters in one block", "(x)\nI, II, III, IV, V, VI \u2014 Note a type.", sagaText{
			Reminder: []string{"(x)"},
			Chapters: []sagaChapter{{[]int{1, 2, 3, 4, 5, 6}, []string{"Note a type."}}}}},
		{"chapter VI alone", "(x)\nI \u2014 A.\nVI \u2014 Add six {R}.", sagaText{
			Reminder: []string{"(x)"},
			Chapters: []sagaChapter{{[]int{1}, []string{"A."}}, {[]int{6}, []string{"Add six {R}."}}}}},
		{"read ahead", "Read ahead (Choose a chapter.)\nI \u2014 A.", sagaText{
			Reminder: []string{"Read ahead (Choose a chapter.)"},
			Chapters: []sagaChapter{{[]int{1}, []string{"A."}}}}},
		{"DFC reminder without sacrifice", "(As this Saga enters and after your draw step, add a lore counter.)\nI \u2014 A.", sagaText{
			Reminder: []string{"(As this Saga enters and after your draw step, add a lore counter.)"},
			Chapters: []sagaChapter{{[]int{1}, []string{"A."}}}}},
		{"trailing keyword line", "(x)\nI \u2014 A.\nV \u2014 Ultimate End \u2014 B.\nIndestructible", sagaText{
			Reminder: []string{"(x)"},
			Chapters: []sagaChapter{{[]int{1}, []string{"A."}}, {[]int{5}, []string{"Ultimate End \u2014 B."}}},
			Extra:    []string{"Indestructible"}}},
		{"bullets belong to the chapter", "(x)\nI \u2014 Choose one \u2014\n\u2022 A.\n\u2022 B.\nII \u2014 C.", sagaText{
			Reminder: []string{"(x)"},
			Chapters: []sagaChapter{{[]int{1}, []string{"Choose one \u2014", "\u2022 A.", "\u2022 B."}}, {[]int{2}, []string{"C."}}}}},
		{"blank lines and spaces", "(x)\n\n  I , II \u2014 A.  \n", sagaText{
			Reminder: []string{"(x)"}, Chapters: []sagaChapter{{[]int{1, 2}, []string{"A."}}}}},
		{"no reminder", "I \u2014 A.", sagaText{Chapters: []sagaChapter{{[]int{1}, []string{"A."}}}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseSagaText(tc.oracle)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got  %+v\nwant %+v", got, tc.want)
			}
		})
	}
}

func TestParseSagaTextMalformed(t *testing.T) {
	for name, oracle := range map[string]string{
		"empty":             "",
		"only reminder":     "(As this Saga enters and after your draw step, add a lore counter.)",
		"chapter no text":   "(x)\nI \u2014 ",
		"hyphen not dash":   "(x)\nI - Create a Knight.",
		"invalid numeral":   "(x)\nIIII \u2014 Create a Knight.",
		"numeral in a word": "(x)\nIf you do \u2014 draw.",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseSagaText(oracle); !errors.Is(err, ErrInvalidCard) {
				t.Errorf("err = %v, want ErrInvalidCard", err)
			}
		})
	}
}

func TestSagaFrame(t *testing.T) {
	tests := []struct {
		name string
		card Card
		want string
		err  error
	}{
		{"white", sagaHistory, "w", nil},
		{"red", sagaFlux, "r", nil},
		{"green", sagaEnts, "g", nil},
		{"two colors", sagaBlink, "m", nil},
		{"land from identity", sagaUrza, "l", nil},
		{"colorless creature saga", sagaBahamut, "", ErrUnsupported},
		{"colorless artifact saga", Card{TypeLine: "Artifact Enchantment \u2014 Saga", ManaCost: "{7}"}, "", ErrUnsupported},
		{"unknown color", Card{TypeLine: "Enchantment \u2014 Saga", Colors: []string{"X"}}, "", ErrUnsupported},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := selectFrame(tc.card)
			if !errors.Is(err, tc.err) {
				t.Fatalf("err = %v, want %v", err, tc.err)
			}
			if tc.err == nil && got.Frame != tc.want {
				t.Errorf("frame = %+v, want %s", got, tc.want)
			}
		})
	}
}

func TestRenderSagaBahamutUnsupported(t *testing.T) {
	img, err := Render(sagaBahamut, nil)
	if !errors.Is(err, ErrUnsupported) || img != nil {
		t.Errorf("Render = %v, %v; want ErrUnsupported", img, err)
	}
}

func TestRenderSagaNoChapters(t *testing.T) {
	c := sagaHistory
	c.OracleText = "(As this Saga enters and after your draw step, add a lore counter.)"
	if _, err := Render(c, nil); !errors.Is(err, ErrInvalidCard) {
		t.Errorf("err = %v, want ErrInvalidCard", err)
	}
}

func TestSagaFramesSize(t *testing.T) {
	for _, f := range []string{"w", "u", "b", "r", "g", "m", "l"} {
		data, err := assetFS.ReadFile("assets/frames/saga/" + f + ".png")
		if err != nil {
			t.Fatal(err)
		}
		cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		t.Logf("saga frame %s: %d x %d", f, cfg.Width, cfg.Height)
		if cfg.Width*7 != cfg.Height*5 {
			t.Errorf("saga frame %s = %d x %d, want the 5:7 card ratio", f, cfg.Width, cfg.Height)
		}
	}
}

// solve runs the saga solver for a card at full size.
func solveSaga(t *testing.T, c Card) (*sagaBody, sagaPlan) {
	t.Helper()
	body, err := buildSaga(c)
	if err != nil {
		t.Fatal(err)
	}
	e, err := newEnv(newAssets(), cardPxW, cardPxH, false)
	if err != nil {
		t.Fatal(err)
	}
	plan, err := e.sagaSolve(body)
	if err != nil {
		t.Fatal(err)
	}
	return body, plan
}

func TestSagaSolveFitsAndStacksFit(t *testing.T) {
	H := float64(cardPxH)
	for _, c := range []Card{sagaHistory, sagaFlux, sagaEnts, sagaBlink, sagaUrza, sagaElderDragonWar, sagaKnights, sagaFableFront} {
		t.Run(c.Name, func(t *testing.T) {
			body, plan := solveSaga(t, c)
			if len(plan.tops) != len(body.blocks) {
				t.Fatalf("tops = %d, blocks = %d", len(plan.tops), len(body.blocks))
			}
			end := plan.tops[0]
			for i, blk := range body.blocks {
				if i > 0 && plan.tops[i] < plan.tops[i-1]+plan.heights[i-1]-1e-6 {
					t.Errorf("block %d overlaps block %d", i, i-1)
				}
				if plan.heights[i] < plan.lays[i].Height-1e-6 {
					t.Errorf("block %d shorter than its text", i)
				}
				if n := len(blk.numerals); n > 0 && plan.heights[i] < sagaStackH(n, plan.scale, H)-1e-6 {
					t.Errorf("block %d (%d markers) shorter than its marker stack", i, n)
				}
				end = plan.tops[i] + plan.heights[i]
			}
			if end > sagaChapterBottom*H+1e-6 {
				t.Errorf("chapters end at %.1f, limit %.1f", end, sagaChapterBottom*H)
			}
			if plan.scale < sagaMinMarkerSc-1e-9 || plan.scale > 1 {
				t.Errorf("marker scale %.2f", plan.scale)
			}
		})
	}
}

// Six stacked markers need 0.43 H; the block grows to the stack and the text stays big.
func TestSagaSixMarkersBlock(t *testing.T) {
	body, plan := solveSaga(t, sagaEnts)
	if got := len(body.blocks[0].numerals); got != 6 {
		t.Fatalf("markers = %d, want 6", got)
	}
	if plan.scale != 1 {
		t.Errorf("marker scale = %.2f, want 1 (the stack fits the area)", plan.scale)
	}
	if plan.size != sagaSize*cardPxH {
		t.Errorf("text size = %.1f, want the base %.1f", plan.size, sagaSize*cardPxH)
	}
}

// With a long reminder plus a keyword line the reminder shrinks first, then the
// chapter area starts lower.
func TestSagaLongReminderPushesChapters(t *testing.T) {
	c := sagaElderDragonWar
	c.OracleText += "\nFlying\nIndestructible\nWhenever this Saga becomes the target of a spell or ability an opponent controls, that player loses two life and you gain two life."
	_, plan := solveSaga(t, c)
	if plan.remSize >= sagaReminderSize*cardPxH-1e-9 {
		t.Errorf("reminder size %.1f did not shrink", plan.remSize)
	}
	if plan.tops[0] <= sagaChapterTop*cardPxH {
		t.Errorf("first chapter at %.1f, want below %.1f", plan.tops[0], sagaChapterTop*cardPxH)
	}
}

func TestSagaOptionsAndFooter(t *testing.T) {
	light, err := Render(sagaHistory, nil)
	if err != nil {
		t.Fatal(err)
	}
	dark, err := Render(sagaHistory, nil, WithDarkTextOnWhite())
	if err != nil {
		t.Fatal(err)
	}
	if compareImages(light, dark, 0) == 0 {
		t.Error("WithDarkTextOnWhite did not change the white saga")
	}
	noBottom, err := Render(sagaHistory, nil, WithoutBottomLine())
	if err != nil {
		t.Fatal(err)
	}
	if compareImages(light, noBottom, 0) == 0 {
		t.Error("WithoutBottomLine did not change the saga")
	}
	if b := sagaFooterBox(artistBox); b.x+b.w >= ptBox.x || b.x+b.w/2 != 0.5 {
		t.Errorf("footer box %+v must end left of the P/T box and stay centered", b)
	}
	if b := sagaFooterBox(fbox{0.3, 0, 0.4, 0}); b.w != 0.4 {
		t.Errorf("a narrow box must stay as it is: %+v", b)
	}
}

// A saga face of a DFC keeps the normal marker on the title.
func TestSagaDFCMarkerRenders(t *testing.T) {
	if _, err := Render(sagaFableFront, nil); err != nil {
		t.Fatal(err)
	}
	modal := sagaFableFront
	modal.Face = Face{Kind: FaceModal, OtherTypeLine: "Creature"}
	if _, err := Render(modal, nil); err != nil {
		t.Fatal(err)
	}
}

func TestPwShapeHexPolygon(t *testing.T) {
	p := pwPolygon(pwShapeHex, 100, 100, 40, 48)
	if len(p) != 6 {
		t.Fatalf("points = %d, want 6", len(p))
	}
	if p[0] != (pwPt{100, 76}) || p[3] != (pwPt{100, 124}) {
		t.Errorf("tips = %v %v", p[0], p[3])
	}
	if !pwInside(p, 100, 100) || pwInside(p, 81, 77) {
		t.Error("hexagon inside test")
	}
}
