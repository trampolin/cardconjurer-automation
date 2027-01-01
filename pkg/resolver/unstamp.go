package resolver

import (
	"context"
	"fmt"

	"go.uber.org/zap"

	"cardconjurer-automation/pkg/common"
	"cardconjurer-automation/pkg/decklist_parser"
	"cardconjurer-automation/pkg/scryfall"
)

// Replacement is one row whose stamped printing was swapped.
type Replacement struct {
	// Index is the position in the input cards.
	Index int
	// Old and New are the cards before and after (New keeps count and name).
	Old, New common.CardInfo
}

// Unstamp replaces every row whose printing is stamped (datestamped or
// promo-pack stamped art) with the oldest unstamped printing of the same card
// with the same front artwork, if Scryfall has one (see
// scryfall.Client.UnstampedPrinting). The printings are found with one cached
// batch lookup; searches run only for distinct stamped printings, one after the
// other. Rows without a printing are left alone. Failures never fail a row: the
// row keeps its printing and a warning is logged.
//
// The returned slice is parallel to cards (the input card itself when not
// replaced); reps lists the replaced rows. Cancelling ctx or closing stop (which
// may be nil) returns an error (ErrStopped or ctx.Err() wrapped) and no result.
func Unstamp(ctx context.Context, f Finder, logger *zap.SugaredLogger, cards []common.CardInfo, stop <-chan struct{}) ([]common.CardInfo, []Replacement, error) {
	return unstamp(ctx, f, logger, cards, stop, nil)
}

// unstamp is Unstamp with printings that are already known (no lookup for them).
func unstamp(ctx context.Context, f Finder, logger *zap.SugaredLogger, cards []common.CardInfo, stop <-chan struct{}, known map[scryfall.Identifier]scryfall.Card) ([]common.CardInfo, []Replacement, error) {
	if logger == nil {
		logger = zap.NewNop().Sugar()
	}
	out := make([]common.CardInfo, len(cards))
	copy(out, cards)

	var ids []scryfall.Identifier
	seenID := make(map[scryfall.Identifier]bool)
	for _, c := range cards {
		if c == nil || NeedsLookup(c) {
			continue
		}
		k := scryfall.Identifier{Set: c.GetSet(), CollectorNumber: c.GetCollectorNumber()}.Key()
		if _, ok := known[k]; ok || seenID[k] {
			continue
		}
		seenID[k] = true
		ids = append(ids, scryfall.Identifier{Set: c.GetSet(), CollectorNumber: c.GetCollectorNumber()})
	}
	looked := scryfall.LookupResult{Cards: map[scryfall.Identifier]scryfall.Card{}}
	for k, v := range known {
		looked.Cards[k] = v
	}
	if len(ids) > 0 {
		if err := interrupted(ctx, stop); err != nil {
			return nil, nil, err
		}
		res, err := f.Lookup(ctx, ids)
		if err != nil {
			if ctx.Err() != nil {
				return nil, nil, fmt.Errorf("stamp check cancelled: %w", ctx.Err())
			}
			logger.Warnw("stamp check: printing lookup failed, keeping the printings", "error", err)
		}
		for k, v := range res.Cards {
			looked.Cards[k] = v
		}
	}

	type outcome struct {
		card scryfall.Card
		ok   bool
	}
	memo := make(map[scryfall.Identifier]outcome)
	var reps []Replacement
	for i, c := range cards {
		if c == nil || NeedsLookup(c) {
			continue
		}
		key := scryfall.Identifier{Set: c.GetSet(), CollectorNumber: c.GetCollectorNumber()}.Key()
		card, found := looked.Cards[key]
		if !found || !card.IsStamped() {
			continue
		}
		o, seen := memo[key]
		if !seen {
			if err := interrupted(ctx, stop); err != nil {
				return nil, nil, err
			}
			repl, ok, err := f.UnstampedPrinting(ctx, card)
			if err != nil {
				if ctx.Err() != nil {
					return nil, nil, fmt.Errorf("stamp check cancelled: %w", ctx.Err())
				}
				logger.Warnw("stamp check: search for an unstamped printing failed, keeping the stamped one",
					"name", c.GetNameFront(), "set", card.Set, "collector", card.CollectorNumber, "error", err)
			}
			o = outcome{card: repl, ok: ok && err == nil}
			memo[key] = o
		}
		if !o.ok {
			continue
		}
		n := withPrinting(c, o.card.Set, o.card.CollectorNumber)
		out[i] = n
		reps = append(reps, Replacement{Index: i, Old: c, New: n})
	}
	if err := interrupted(ctx, stop); err != nil {
		return nil, nil, err
	}
	return out, reps, nil
}

func interrupted(ctx context.Context, stop <-chan struct{}) error {
	select {
	case <-stop:
		return ErrStopped
	case <-ctx.Done():
		return fmt.Errorf("lookup cancelled: %w", ctx.Err())
	default:
		return nil
	}
}

// withPrinting copies a card with another set and collector number; count, name
// as written and input line are kept.
func withPrinting(c common.CardInfo, set, collector string) common.CardInfo {
	if src, ok := c.(*decklist_parser.Card); ok {
		n := *src
		n.Set, n.CollectorNumber = set, collector
		return &n
	}
	name := c.GetNameFront()
	if b := c.GetNameBack(); b != "" {
		name += " // " + b
	}
	return decklist_parser.NewCard(c.GetCount(), name, set, collector)
}
