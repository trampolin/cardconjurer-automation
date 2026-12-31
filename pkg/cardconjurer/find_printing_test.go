package cardconjurer

import (
	"context"
	"errors"
	"strings"
	"testing"

	"go.uber.org/zap"
)

func TestFindPrinting(t *testing.T) {
	good := []importOption{{"Island (LEA #288)", "0"}}
	other := []importOption{{"Island (LEB #1)", "5"}}
	zeros := []importOption{{"Island (LEA #0288)", "7"}}
	narrowedText := "Island%20set:lea%20cn:288"

	tests := []struct {
		name       string
		set, num   string
		responses  map[string]interface{} // text -> []importOption or error
		wantSource string
		wantCalls  []string
		wantErr    []error
		wantStr    []string
		wantFall   bool
	}{
		{"narrowed succeeds", "lea", "288", map[string]interface{}{narrowedText: good}, "narrowed", []string{narrowedText}, nil, nil, false},
		{"narrowed empty, plain ok", "lea", "288", map[string]interface{}{narrowedText: []importOption(nil), "Island": good}, "plain", []string{narrowedText, "Island"}, nil, nil, false},
		{"narrowed unresolvable, plain ok", "lea", "288", map[string]interface{}{narrowedText: other, "Island": good}, "plain", []string{narrowedText, "Island"}, nil, nil, false},
		{"both fail, plain has options", "lea", "288", map[string]interface{}{narrowedText: []importOption(nil), "Island": other},
			"", []string{narrowedText, "Island"}, []error{ErrPrintingNotFound, ErrNoSearchResults}, []string{"narrowed search", "plain search"}, false},
		{"both empty", "lea", "288", map[string]interface{}{narrowedText: []importOption(nil), "Island": []importOption(nil)},
			"", []string{narrowedText, "Island"}, []error{ErrNoSearchResults}, []string{`no search results for "Island"`}, false},
		{"empty collector skips narrowing", "lea", "", map[string]interface{}{"Island": other},
			"", []string{"Island"}, []error{ErrPrintingNotFound}, nil, false},
		{"empty set skips narrowing", "", "288", map[string]interface{}{"Island": good},
			"", []string{"Island"}, []error{ErrPrintingNotFound}, nil, false},
		{"search error returned at once", "lea", "288", map[string]interface{}{narrowedText: context.Canceled},
			"", []string{narrowedText}, []error{context.Canceled}, nil, false},
		{"leading zero via plain", "lea", "288", map[string]interface{}{narrowedText: []importOption(nil), "Island": zeros}, "plain", []string{narrowedText, "Island"}, nil, nil, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			search := func(text string) ([]importOption, error) {
				calls = append(calls, text)
				switch v := tc.responses[text].(type) {
				case []importOption:
					return v, nil
				case error:
					return nil, v
				}
				t.Fatalf("unexpected search %q", text)
				return nil, nil
			}
			opts, res, source, err := findPrinting(zap.NewNop().Sugar(), search, "Island", "", tc.set, tc.num)
			if strings.Join(calls, "|") != strings.Join(tc.wantCalls, "|") {
				t.Errorf("calls %v, want %v", calls, tc.wantCalls)
			}
			if len(tc.wantErr) > 0 {
				if err == nil {
					t.Fatalf("want error, got source %q", source)
				}
				for _, we := range tc.wantErr {
					if !errors.Is(err, we) {
						t.Errorf("err %v does not wrap %v", err, we)
					}
				}
				for _, s := range tc.wantStr {
					if !strings.Contains(err.Error(), s) {
						t.Errorf("err %q does not contain %q", err, s)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if source != tc.wantSource || len(opts) == 0 || res.Fallback != tc.wantFall {
				t.Errorf("got source %q opts %d fallback %v; want %q fallback %v", source, len(opts), res.Fallback, tc.wantSource, tc.wantFall)
			}
		})
	}
}

func TestFindPrintingNarrowedEqualsPlain(t *testing.T) {
	// Same texts never happen with a set and collector, but a missing one must
	// call search exactly once.
	calls := 0
	_, _, _, err := findPrinting(zap.NewNop().Sugar(), func(string) ([]importOption, error) {
		calls++
		return nil, nil
	}, "Island", "", "", "")
	if calls != 1 || !errors.Is(err, ErrNoSearchResults) {
		t.Errorf("calls %d, err %v", calls, err)
	}
}
