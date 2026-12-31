package cardconjurer

import (
	"errors"
	"strings"
	"testing"
)

func TestImportSearchText(t *testing.T) {
	tests := []struct {
		name           string
		front, back    string
		set, collector string
		narrow         bool
		want           string
	}{
		{"narrow simple", "Island", "", "LEA", "288", true, "Island%20set:lea%20cn:288"},
		{"plain simple", "Island", "", "LEA", "288", false, "Island"},
		{"plst", "An Offer You Can't Refuse", "", "plst", "SNC-51", true, "An Offer You Can't Refuse%20set:plst%20cn:SNC-51"},
		{"dfc", "Delver of Secrets", "Insectile Aberration", "isd", "51", true, "Delver of Secrets // Insectile Aberration%20set:isd%20cn:51"},
		{"dfc plain", "Delver of Secrets", "Insectile Aberration", "isd", "51", false, "Delver of Secrets // Insectile Aberration"},
		{"star", "Lightning Bolt", "", "plst", "★", true, "Lightning Bolt%20set:plst%20cn:★"},
		{"escape name", "A&B #1 100%+", "", "x", "1", true, "A%26B %231 100%25%2B%20set:x%20cn:1"},
		{"escape collector", "N", "", "x", "1+2&3#4%5", true, "N%20set:x%20cn:1%2B2%263%234%255"},
		{"escape plain", "A&B", "", "x", "1", false, "A%26B"},
		{"empty collector is plain", "N", "", "x", "", true, "N"},
		{"empty set is plain", "N", "", "", "1", true, "N"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := importSearchText(tc.front, tc.back, tc.set, tc.collector, tc.narrow); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestNormalizeCollector(t *testing.T) {
	tests := map[string]string{
		"07": "7", "007a": "7a", "0": "0", "00": "0", "7": "7", "10": "10",
		"SNC-051": "snc-051", "SNC-51": "snc-51", "★": "★", "": "", " 05 ": "5", "0a": "0a",
	}
	for in, want := range tests {
		if got := normalizeCollector(in); got != want {
			t.Errorf("normalizeCollector(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolvePrinting(t *testing.T) {
	tests := []struct {
		name      string
		opts      []importOption
		set, num  string
		wantVals  []string
		wantColl  string
		fallback  bool
		wantErr   bool
		ambiguous bool
	}{
		{"exact wins over normalized", []importOption{{"A (X #07)", "a"}, {"A (X #7)", "b"}}, "x", "7", []string{"b"}, "7", false, false, false},
		{"normalized unique", []importOption{{"A (X #07)", "a"}, {"A (Y #7)", "b"}}, "x", "7", []string{"a"}, "07", true, false, false},
		{"request has zeros", []importOption{{"A (X #7a)", "a"}}, "x", "007a", []string{"a"}, "7a", true, false, false},
		{"normalized ambiguous", []importOption{{"A (X #07)", "a"}, {"A (X #007)", "b"}}, "x", "7", nil, "", false, true, true},
		{"dfc same collector", []importOption{{"A (X #07)", "a"}, {"B (X #07)", "b"}}, "x", "7", []string{"a", "b"}, "07", true, false, false},
		{"set mismatch", []importOption{{"A (Y #7)", "a"}}, "x", "7", nil, "", false, true, false},
		{"plst case-insensitive", []importOption{{"An Offer You Can't Refuse (PLST #SNC-51)", "3"}}, "plst", "snc-51", []string{"3"}, "snc-51", false, false, false},
		{"plst upper csv", []importOption{{"An Offer You Can't Refuse (PLST #SNC-51)", "3"}}, "PLST", "SNC-51", []string{"3"}, "snc-51", false, false, false},
		{"letter first not normalized", []importOption{{"A (X #SNC-051)", "a"}}, "x", "SNC-51", nil, "", false, true, false},
		{"empty collector", []importOption{{"A (X #7)", "a"}}, "x", "", nil, "", false, true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r, err := resolvePrinting(tc.opts, tc.set, tc.num)
			if tc.wantErr {
				if !errors.Is(err, ErrPrintingNotFound) {
					t.Fatalf("err = %v, want ErrPrintingNotFound", err)
				}
				if tc.ambiguous && !strings.Contains(err.Error(), "ambiguous") {
					t.Errorf("err %q should say ambiguous", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			var vals []string
			for _, o := range r.Options {
				vals = append(vals, o.Value)
			}
			if strings.Join(vals, ",") != strings.Join(tc.wantVals, ",") {
				t.Errorf("options %v, want %v", vals, tc.wantVals)
			}
			if r.Collector != tc.wantColl || r.Fallback != tc.fallback {
				t.Errorf("got (%q,%v), want (%q,%v)", r.Collector, r.Fallback, tc.wantColl, tc.fallback)
			}
		})
	}
}

func TestSelectFaceOptionAmbiguousAndFirstPrinting(t *testing.T) {
	opts := []importOption{{"A (X #07)", "a"}, {"A (X #007)", "b"}}
	if _, err := selectFaceOption(opts, "x", "7", "A", false); !errors.Is(err, ErrPrintingNotFound) {
		t.Errorf("err = %v, want ErrPrintingNotFound", err)
	}
	if _, ok := firstPrintingOption(opts, "x", "7"); ok {
		t.Error("ambiguous collector must not resolve")
	}
	if o, ok := firstPrintingOption(opts[:1], "x", "7"); !ok || o.Value != "a" {
		t.Errorf("got (%v,%v)", o, ok)
	}
}
