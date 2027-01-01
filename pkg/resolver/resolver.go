// Package resolver gives the rows of a name list their printing: every row
// without a set and collector number gets the oldest paper printing from
// Scryfall (see scryfall.Client.OldestPrinting). The CLI and the HTTP API share
// it.
package resolver

import (
	"context"
	"errors"
	"fmt"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/scryfall"
)

// ErrStopped is returned by Resolve when the graceful stop channel was closed
// before the lookup finished.
var ErrStopped = errors.New("lookup stopped")

// Finder is what Resolve and Unstamp need from Scryfall; scryfall.Source implements it.
type Finder interface {
	OldestPrinting(ctx context.Context, name string) (scryfall.Card, error)
	Lookup(ctx context.Context, ids []scryfall.Identifier) (scryfall.LookupResult, error)
	UnstampedPrinting(ctx context.Context, card scryfall.Card) (scryfall.Card, bool, error)
}

// Result is the outcome of a complete lookup. Both slices are parallel to the
// input cards.
type Result struct {
	// Cards holds the card to render: the input card itself for rows with a
	// pinned printing, a new card with Scryfall's name, set and collector number
	// for looked-up rows, nil for rows that failed.
	Cards []common.CardInfo
	// Errs holds the failure of a row (nil for the others).
	Errs []error
}

// NameKey is the key under which rows share one search: the trimmed,
// lowercased front name with collapsed white space.
func NameKey(front string) string { return scryfall.NormalizeName(front) }

// Resolve looks up the printing of every card without a set and collector
// number: one search per distinct front name (case-insensitive), one after the
// other. A name that is not found or fails only fails its own rows.
//
// Cancelling ctx is the hard stop; closing stop (which may be nil) is the
// graceful stop: the lookup in flight finishes, no further one starts. Both
// return an error (ctx.Err() wrapped, or ErrStopped) and an empty result.
func Resolve(ctx context.Context, f Finder, logger *zap.SugaredLogger, cards []common.CardInfo, stop <-chan struct{}) (Result, error) {
	if logger == nil {
		logger = zap.NewNop().Sugar()
	}
	type outcome struct {
		card scryfall.Card
		err  error
	}
	memo := make(map[string]outcome)
	known := make(map[scryfall.Identifier]scryfall.Card)
	res := Result{Cards: make([]common.CardInfo, len(cards)), Errs: make([]error, len(cards))}

	for i, c := range cards {
		if !NeedsLookup(c) {
			res.Cards[i] = c
			continue
		}
		key := NameKey(c.GetNameFront())
		o, seen := memo[key]
		if !seen {
			select {
			case <-stop:
				return Result{}, ErrStopped
			case <-ctx.Done():
				return Result{}, fmt.Errorf("lookup cancelled: %w", ctx.Err())
			default:
			}
			card, err := f.OldestPrinting(ctx, c.GetNameFront())
			if err != nil && ctx.Err() != nil {
				return Result{}, fmt.Errorf("lookup cancelled: %w", ctx.Err())
			}
			o = outcome{card: card, err: err}
			memo[key] = o
			if err != nil {
				logger.Warnw("oldest printing lookup failed", "name", c.GetNameFront(), "error", err)
			} else {
				logger.Infow("oldest printing found", "name", card.Name, "set", card.Set, "collector", card.CollectorNumber)
			}
		}
		if o.err != nil {
			res.Errs[i] = o.err
			continue
		}
		resolved := decklist_parser.NewCard(c.GetCount(), o.card.Name, o.card.Set, o.card.CollectorNumber)
		if src, ok := c.(*decklist_parser.Card); ok {
			resolved.Line = src.Line
		}
		res.Cards[i] = resolved
		known[scryfall.Identifier{Set: o.card.Set, CollectorNumber: o.card.CollectorNumber}.Key()] = o.card
	}
	cards2, _, err := unstamp(ctx, f, logger, res.Cards, stop, known)
	if err != nil {
		return Result{}, err
	}
	res.Cards = cards2
	return res, nil
}

// NeedsLookup reports whether a card still needs a lookup (no printing).
func NeedsLookup(c common.CardInfo) bool {
	return c.GetSet() == "" || c.GetCollectorNumber() == ""
}
