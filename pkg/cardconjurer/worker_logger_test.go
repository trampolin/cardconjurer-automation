package cardconjurer

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
	"go.uber.org/zap/zaptest/observer"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
)

// handleCard must not mutate w.logger; per-card logs carry card and worker_id.
func TestHandleCardUsesPerCardLogger(t *testing.T) {
	two := &decklist_parser.Card{Count: 1, Name: "A // B", NameFront: "A", NameBack: "B", Set: "isd", CollectorNumber: "51"}
	cfg := &Config{ProjectName: "p", OutputCardsFolder: t.TempDir(), SkipExistingCards: true}
	if err := os.WriteFile(faceTargetPath(cfg, two, frontFace(two)), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	core, logs := observer.New(zapcore.DebugLevel)
	w := newWorker(7, zap.New(core).Sugar(), cfg)
	before := w.logger
	w.render = func(log *zap.SugaredLogger, _ common.CardInfo, _ face, _ context.Context) (string, error) {
		log.Info("inside render")
		return "transform", nil
	}

	if _, err := w.handleCard(two, context.Background()); err != nil {
		t.Fatal(err)
	}
	if w.logger != before {
		t.Error("w.logger was reassigned by handleCard")
	}

	entries := logs.All()
	if len(entries) < 3 {
		t.Fatalf("expected several log entries, got %d", len(entries))
	}
	var sawRender bool
	for _, e := range entries {
		ctx := e.ContextMap()
		if ctx["card"] != two.GetFullName() {
			t.Errorf("entry %q: card = %v, want %q", e.Message, ctx["card"], two.GetFullName())
		}
		if ctx["worker_id"] != int64(7) {
			t.Errorf("entry %q: worker_id = %v, want 7", e.Message, ctx["worker_id"])
		}
		if e.Message == "inside render" {
			sawRender = true
		}
	}
	if !sawRender {
		t.Error("render hook log entry missing")
	}

	// A log through the worker logger after the card carries no card field.
	w.logger.Info("after")
	last := logs.All()[len(logs.All())-1]
	if _, ok := last.ContextMap()["card"]; ok {
		t.Error("worker logger leaked the card field")
	}
}

func TestCheckBackLayoutAllLayouts(t *testing.T) {
	for _, l := range []string{"transform", "modal_dfc", "double_faced_token", "reversible_card", "battle"} {
		if err := checkBackLayout(l, "F", "B", "1"); err != nil {
			t.Errorf("layout %q: unexpected error %v", l, err)
		}
	}
	for _, l := range []string{"normal", "split", "flip", "aftermath", "adventure", "saga"} {
		err := checkBackLayout(l, "F", "B", "1")
		if !errors.Is(err, errNotDoubleFaced) {
			t.Errorf("layout %q: want errNotDoubleFaced, got %v", l, err)
		}
	}
	err := checkBackLayout("", "Front Name", "Back Name", "99")
	if err == nil || errors.Is(err, errNotDoubleFaced) {
		t.Fatalf("empty layout: got %v", err)
	}
	if !containsAll(err.Error(), `"Front Name"`, `"Back Name"`, "scryfallCard[99].layout", "could not be read") {
		t.Errorf("message lacks details: %q", err)
	}
}

// Back-only and front+back paths keep the per-card logger and w.logger intact,
// including the errNotDoubleFaced outcome.
func TestHandleCardLoggerBackPaths(t *testing.T) {
	card := &decklist_parser.Card{Count: 1, Name: "A // B", NameFront: "A", NameBack: "B", Set: "isd", CollectorNumber: "51"}
	tests := []struct {
		name      string
		frontFile bool
		render    func(log *zap.SugaredLogger, f face) (string, error)
	}{
		{"back-only not double-faced", true, func(log *zap.SugaredLogger, f face) (string, error) {
			log.Info("render")
			return "", errNotDoubleFaced
		}},
		{"front then back disagrees", false, func(log *zap.SugaredLogger, f face) (string, error) {
			log.Info("render")
			if f == backFace(card) {
				return "", errNotDoubleFaced
			}
			return "transform", nil
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{ProjectName: "p", OutputCardsFolder: t.TempDir(), SkipExistingCards: tc.frontFile}
			if tc.frontFile {
				if err := os.WriteFile(faceTargetPath(cfg, card, frontFace(card)), []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			core, logs := observer.New(zapcore.DebugLevel)
			w := newWorker(3, zap.New(core).Sugar(), cfg)
			before := w.logger
			w.render = func(log *zap.SugaredLogger, _ common.CardInfo, f face, _ context.Context) (string, error) {
				return tc.render(log, f)
			}
			_, _ = w.handleCard(card, context.Background())
			if w.logger != before {
				t.Error("w.logger reassigned")
			}
			for _, e := range logs.All() {
				if e.ContextMap()["card"] != card.GetFullName() {
					t.Errorf("entry %q missing card field", e.Message)
				}
			}
		})
	}
}

func containsAll(s string, subs ...string) bool {
	for _, sub := range subs {
		if !strings.Contains(s, sub) {
			return false
		}
	}
	return true
}
