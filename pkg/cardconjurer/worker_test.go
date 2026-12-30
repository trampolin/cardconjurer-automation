package cardconjurer

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"testing"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/report"
)

type faceResult struct {
	layout string
	err    error
}

func TestHandleCard(t *testing.T) {
	boom := errors.New("boom")
	notDFC := fmt.Errorf("back import reports layout \"split\": %w", errNotDoubleFaced)
	single := &decklist_parser.Card{Count: 1, Name: "Island", NameFront: "Island", Set: "lea", CollectorNumber: "1"}
	two := &decklist_parser.Card{Count: 1, Name: "A // B", NameFront: "A", NameBack: "B", Set: "isd", CollectorNumber: "51"}

	tests := []struct {
		name       string
		card       common.CardInfo
		skip       bool
		existing   []string // "front" / "back" files present beforehand
		front      faceResult
		back       faceResult
		wantStatus report.Status
		wantBack   bool
		wantErr    error // matched with errors.Is; nil = no error
		wantCalls  []string
	}{
		{name: "single-faced", card: single, wantStatus: report.StatusRendered, wantCalls: []string{"front"}},
		{name: "single-faced skipped", card: single, skip: true, existing: []string{"front"}, wantStatus: report.StatusSkipped},
		{name: "dfc both faces", card: two, front: faceResult{layout: "transform"}, back: faceResult{layout: "transform"},
			wantStatus: report.StatusRendered, wantBack: true, wantCalls: []string{"front", "back"}},
		{name: "split fresh render", card: two, front: faceResult{layout: "split"},
			wantStatus: report.StatusRendered, wantCalls: []string{"front"}},
		{name: "back-only dfc", card: two, skip: true, existing: []string{"front"}, back: faceResult{layout: "modal_dfc"},
			wantStatus: report.StatusRendered, wantBack: true, wantCalls: []string{"back"}},
		{name: "back-only not dfc", card: two, skip: true, existing: []string{"front"}, back: faceResult{err: notDFC},
			wantStatus: report.StatusSkipped, wantCalls: []string{"back"}},
		{name: "back layout mismatch", card: two, front: faceResult{layout: "transform"}, back: faceResult{err: notDFC},
			wantErr: errNotDoubleFaced, wantCalls: []string{"front", "back"}},
		{name: "front fails", card: two, front: faceResult{err: boom},
			wantErr: boom, wantCalls: []string{"front"}},
		{name: "back fails", card: two, front: faceResult{layout: "transform"}, back: faceResult{err: boom},
			wantErr: boom, wantCalls: []string{"front", "back"}},
		{name: "back-only fails", card: two, skip: true, existing: []string{"front"}, back: faceResult{err: boom},
			wantErr: boom, wantCalls: []string{"back"}},
		{name: "both files exist", card: two, skip: true, existing: []string{"front", "back"},
			wantStatus: report.StatusSkipped, wantBack: true},
		{name: "back exists, front rendered", card: two, skip: true, existing: []string{"back"}, front: faceResult{layout: "transform"},
			wantStatus: report.StatusRendered, wantBack: true, wantCalls: []string{"front"}},
		{name: "back exists, front rendered, not dfc", card: two, skip: true, existing: []string{"back"}, front: faceResult{layout: "split"},
			wantStatus: report.StatusRendered, wantCalls: []string{"front"}},
		{name: "files ignored without skip", card: two, existing: []string{"front", "back"},
			front: faceResult{layout: "transform"}, back: faceResult{layout: "transform"},
			wantStatus: report.StatusRendered, wantBack: true, wantCalls: []string{"front", "back"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			out := t.TempDir()
			cfg := &Config{ProjectName: "p", OutputCardsFolder: out, SkipExistingCards: tc.skip}
			for _, e := range tc.existing {
				f := frontFace(tc.card)
				if e == "back" {
					f = backFace(tc.card)
				}
				if err := os.WriteFile(faceTargetPath(cfg, tc.card, f), []byte("x"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			w := newWorker(1, zap.NewNop().Sugar(), cfg)
			var calls []string
			w.render = func(_ *zap.SugaredLogger, _ common.CardInfo, f face, _ context.Context) (string, error) {
				calls = append(calls, f.label())
				r := tc.front
				if f.Back {
					r = tc.back
				}
				return r.layout, r.err
			}

			got, err := w.handleCard(tc.card, context.Background())
			if tc.wantErr != nil {
				if !errors.Is(err, tc.wantErr) {
					t.Fatalf("err = %v, want %v", err, tc.wantErr)
				}
			} else if err != nil {
				t.Fatalf("unexpected error: %v", err)
			} else if got.Status != tc.wantStatus || got.HasBack != tc.wantBack {
				t.Errorf("outcome = %+v, want status %s hasBack %v", got, tc.wantStatus, tc.wantBack)
			}
			if !reflect.DeepEqual(calls, tc.wantCalls) {
				t.Errorf("render calls = %v, want %v", calls, tc.wantCalls)
			}
		})
	}
}

func TestFirstPrintingOption(t *testing.T) {
	opts := []importOption{{"Fire (APC #128)", "20"}, {"Ice (APC #128)", "21"}, {"Fire (MH2 #290)", "3"}}
	if o, ok := firstPrintingOption(opts, " apc ", "128"); !ok || o.Value != "20" {
		t.Errorf("got %+v, %v", o, ok)
	}
	if _, ok := firstPrintingOption(opts, "apc", "1"); ok {
		t.Error("unexpected match")
	}
	if _, ok := firstPrintingOption(nil, "apc", "128"); ok {
		t.Error("unexpected match on no options")
	}
}
