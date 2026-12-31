package scryfall

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestToRenderCardLoyalty(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "planeswalker_liliana.json"))
	if err != nil {
		t.Fatal(err)
	}
	var c Card
	if err := json.Unmarshal(data, &c); err != nil {
		t.Fatal(err)
	}
	if c.Loyalty != "3" {
		t.Fatalf("decoded Loyalty = %q, want 3", c.Loyalty)
	}
	rc, err := ToRenderCard(c)
	if err != nil {
		t.Fatal(err)
	}
	if rc.Loyalty != "3" {
		t.Errorf("Loyalty = %q, want 3", rc.Loyalty)
	}
	if rc.TypeLine != "Legendary Planeswalker \u2014 Liliana" || !strings.HasPrefix(rc.OracleText, "+1: ") {
		t.Errorf("unexpected mapping: %q / %q", rc.TypeLine, rc.OracleText)
	}
	if !strings.Contains(rc.OracleText, "\n\u22122: ") {
		t.Errorf("oracle text lost U+2212: %q", rc.OracleText)
	}
}
