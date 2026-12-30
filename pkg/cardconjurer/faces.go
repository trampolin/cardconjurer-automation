package cardconjurer

import (
	"path/filepath"

	"cardconjurer-automation/pkg/common"
)

// face is one side of a card that is rendered to its own PNG.
type face struct {
	Name string // face name: import search/option match and artwork file name
	Back bool
}

func frontFace(card common.CardInfo) face { return face{Name: card.GetNameFront()} }
func backFace(card common.CardInfo) face  { return face{Name: card.GetNameBack(), Back: true} }

func (f face) label() string {
	if f.Back {
		return "back"
	}
	return "front"
}

// faceTargetPath is the single place that decides where a rendered face lives.
func faceTargetPath(config *Config, card common.CardInfo, f face) string {
	name := common.CardFileName(config.ProjectName, card)
	if f.Back {
		name = common.CardFileNameBack(config.ProjectName, card)
	}
	return filepath.Join(config.OutputCardsFolder, name)
}

// cardPlan is the decision, before any browser work, of what a card needs.
type cardPlan struct {
	// RenderFront: the front PNG has to be rendered.
	RenderFront bool
	// NeedLayout: the Scryfall layout must be read from the page to know
	// whether the card has a back (card has a back name and its back file is
	// not already there). When the front is not rendered the front is imported
	// only to read the layout.
	NeedLayout bool
	// RenderBack: if the layout is physically double-faced, the back PNG has to
	// be rendered.
	RenderBack bool
	// Done: nothing to render or read; the card is skipped. HasBack then tells
	// whether the existing back file is part of the card.
	Done    bool
	HasBack bool
}

// planCard decides per face what to do. skipExisting and the *Exists flags
// come from the file system; hasNameBack is whether the decklist row has a
// back face name. A face whose file exists is not rendered again (only with
// skipExisting).
//
// Known cost: a split or adventure card has a back name but never a back file,
// so under skipExisting with an existing front NeedLayout stays true and the
// card is imported once per run to learn it has no back (result: skipped).
func planCard(skipExisting, hasNameBack, frontExists, backExists bool) cardPlan {
	frontSkip := skipExisting && frontExists
	backSkip := skipExisting && backExists
	p := cardPlan{RenderFront: !frontSkip}
	switch {
	case !hasNameBack:
		p.Done = frontSkip
	case frontSkip && backSkip:
		// Both files exist: take the back from disk without importing (cheap
		// shortcut, the layout is not re-checked; handleCard logs this).
		p.Done = true
		p.HasBack = true
	default:
		p.NeedLayout = true
		p.RenderBack = !backSkip
	}
	return p
}
