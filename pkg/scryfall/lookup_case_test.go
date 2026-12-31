package scryfall

import (
	"context"
	"testing"
)

func plstCards() []Card {
	return []Card{{ID: "c1", Name: "Curiosity", Layout: "normal", Set: "plst", CollectorNumber: "8ED-72"}}
}

func TestLookupCollectorNumberCase(t *testing.T) {
	tests := []struct {
		name     string
		in       Identifier
		wantReqs []string // collector numbers sent, one entry per request
		found    bool
	}{
		{"upper sent as written", Identifier{"PLST", " 8ED-72 "}, []string{"8ED-72"}, true},
		{"lower retried uppercased", Identifier{"plst", "8ed-72"}, []string{"8ed-72", "8ED-72"}, true},
		{"numeric miss not retried", Identifier{"plst", "9999"}, []string{"9999"}, false},
		{"unknown with letters retried once", Identifier{"plst", "zzz-1"}, []string{"zzz-1", "ZZZ-1"}, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			api := newFakeAPI(t, plstCards())
			c := newTestClient(t, api.srv.URL)
			res, err := c.Lookup(context.Background(), []Identifier{tc.in})
			if err != nil {
				t.Fatal(err)
			}
			var sent []string
			for _, r := range api.requests() {
				if len(r.ids) != 1 || r.ids[0].Set != "plst" {
					t.Fatalf("unexpected request ids %+v", r.ids)
				}
				sent = append(sent, r.ids[0].CollectorNumber)
			}
			if len(sent) != len(tc.wantReqs) {
				t.Fatalf("requests = %v, want %v", sent, tc.wantReqs)
			}
			for i := range sent {
				if sent[i] != tc.wantReqs[i] {
					t.Fatalf("requests = %v, want %v", sent, tc.wantReqs)
				}
			}
			if tc.found {
				if len(res.NotFound) != 0 {
					t.Fatalf("NotFound = %v", res.NotFound)
				}
				for _, id := range []Identifier{{"PLST", "8ED-72"}, {"plst", "8ed-72"}} {
					if card, err := res.For(id); err != nil || card.Name != "Curiosity" {
						t.Errorf("For(%v) = %v, %v", id, card.Name, err)
					}
				}
			} else if len(res.NotFound) != 1 || len(res.Cards) != 0 {
				t.Errorf("NotFound = %v Cards = %v", res.NotFound, res.Cards)
			}
		})
	}
}

func TestLookupCaseCachedRegardlessOfInput(t *testing.T) {
	api := newFakeAPI(t, plstCards())
	c := newTestClient(t, api.srv.URL)
	if _, err := c.Lookup(context.Background(), ids("plst", "8ED-72")); err != nil {
		t.Fatal(err)
	}
	res, err := c.Lookup(context.Background(), ids("PLST", "8ed-72"))
	if err != nil || len(res.Cards) != 1 || len(api.requests()) != 1 {
		t.Fatalf("cards=%d reqs=%d err=%v", len(res.Cards), len(api.requests()), err)
	}
}

func TestLookupFirstCasingWins(t *testing.T) {
	api := newFakeAPI(t, plstCards())
	c := newTestClient(t, api.srv.URL)
	res, err := c.Lookup(context.Background(), ids("plst", "8ED-72", "plst", "8ed-72"))
	if err != nil || len(res.Cards) != 1 || len(api.requests()) != 1 {
		t.Fatalf("cards=%d reqs=%d err=%v", len(res.Cards), len(api.requests()), err)
	}
}
