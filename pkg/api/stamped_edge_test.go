package api

import (
	"testing"
)

func TestCSVJobRewriteKeepsBOMHeaderAndDuplicateRows(t *testing.T) {
	src := stampedSource()
	e := newEnv(t, envOpts{source: src})
	const in = "\ufeffCount,Card Name,Set Code,Collector Number\n1,Card B,7ed,s2\n2,\"Card, A\",7ed,1\n1,Card B,7ed,s2\n"
	v := e.startJobNL(text("project", "deck"), text("decklistText", in))
	e.waitDone(v.ID)
	done := e.nlJob(v.ID)
	if done.Summary["rendered"] != 3 {
		t.Fatalf("done = %+v", done)
	}
	if src.unstampCount() != 1 {
		t.Errorf("searches = %d, want 1 for two identical stamped rows", src.unstampCount())
	}
	const want = "\ufeffCount,Card Name,Set Code,Collector Number\n1,Card B,7ed,2\n2,\"Card, A\",7ed,1\n1,Card B,7ed,2\n"
	if got := e.readFile(e.projectFile("deck.csv")); got != want {
		t.Errorf("csv = %q, want %q", got, want)
	}
}
