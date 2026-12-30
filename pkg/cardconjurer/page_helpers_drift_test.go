package cardconjurer

import (
	"strconv"
	"strings"
	"testing"
)

// canvasStableJS hardcodes the quiet period; it must match canvasQuietPeriod.
func TestCanvasStableJSMatchesQuietPeriod(t *testing.T) {
	want := ">= " + strconv.Itoa(int(canvasQuietPeriod.Milliseconds()))
	if !strings.Contains(canvasStableScript(canvasQuietPeriod), want) {
		t.Errorf("canvasStableJS does not contain %q; script and canvasQuietPeriod drifted", want)
	}
}
