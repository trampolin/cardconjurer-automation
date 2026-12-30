package cardconjurer

import (
	"context"
	"errors"
	"os"
	"testing"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/report"
)

// A cancelled context during a back render is a failure, never a
// "not double-faced" outcome, and no outcome claims a back or a status.
func TestHandleCardContextErrorsAreFailures(t *testing.T) {
	two := &decklist_parser.Card{Count: 1, Name: "A // B", NameFront: "A", NameBack: "B", Set: "isd", CollectorNumber: "51"}
	tests := []struct {
		name     string
		skip     bool
		existing bool
		frontErr error
		backErr  error
		want     error
	}{
		{"back-only canceled", true, true, nil, context.Canceled, context.Canceled},
		{"back after front canceled", false, false, nil, context.Canceled, context.Canceled},
		{"back deadline", false, false, nil, context.DeadlineExceeded, context.DeadlineExceeded},
		{"front canceled", false, false, context.Canceled, nil, context.Canceled},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &Config{ProjectName: "p", OutputCardsFolder: t.TempDir(), SkipExistingCards: tc.skip}
			if tc.existing {
				if err := os.WriteFile(faceTargetPath(cfg, two, frontFace(two)), []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			w := newWorker(1, zap.NewNop().Sugar(), cfg)
			w.render = func(_ *zap.SugaredLogger, _ common.CardInfo, f face, _ context.Context) (string, error) {
				if f.Back {
					return "", tc.backErr
				}
				return "transform", tc.frontErr
			}
			got, err := w.handleCard(two, context.Background())
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if errors.Is(err, errNotDoubleFaced) {
				t.Errorf("context error misreported as errNotDoubleFaced: %v", err)
			}
			if got.HasBack || got.Status == report.StatusRendered || got.Status == report.StatusSkipped {
				t.Errorf("failure outcome must be empty, got %+v", got)
			}
		})
	}
}

// Every failure path returns an outcome without HasBack.
func TestHandleCardFailureOutcomeHasNoBack(t *testing.T) {
	two := &decklist_parser.Card{Count: 1, Name: "A // B", NameFront: "A", NameBack: "B", Set: "isd", CollectorNumber: "51"}
	cfg := &Config{ProjectName: "p", OutputCardsFolder: t.TempDir()}
	w := newWorker(1, zap.NewNop().Sugar(), cfg)
	w.render = func(_ *zap.SugaredLogger, _ common.CardInfo, f face, _ context.Context) (string, error) {
		if f.Back {
			return "", errNotDoubleFaced
		}
		return "transform", nil
	}
	got, err := w.handleCard(two, context.Background())
	if !errors.Is(err, errNotDoubleFaced) || got.HasBack {
		t.Errorf("got %+v, %v", got, err)
	}
}
