package cardconjurer

import (
	"path/filepath"
	"testing"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
)

func TestFaceTargetPathUnsanitizedProject(t *testing.T) {
	out := t.TempDir()
	cfg := &Config{ProjectName: "My Deck/../x", OutputCardsFolder: out}
	var card common.CardInfo = &decklist_parser.Card{Count: 1, Name: "A // B", NameFront: "A", NameBack: "B", Set: "s", CollectorNumber: "1"}

	if got, want := faceTargetPath(cfg, card, frontFace(card)), filepath.Join(out, common.CardFileName(cfg.ProjectName, card)); got != want {
		t.Errorf("front = %q, want %q", got, want)
	}
	if got, want := faceTargetPath(cfg, card, backFace(card)), filepath.Join(out, common.CardFileNameBack(cfg.ProjectName, card)); got != want {
		t.Errorf("back = %q, want %q", got, want)
	}
	if got, want := faceTargetPath(cfg, card, frontFace(card)), filepath.Join(out, "my_deckx_a_s_1.png"); got != want {
		t.Errorf("front = %q, want %q", got, want)
	}
}
