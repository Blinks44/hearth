package kube

import (
	"strings"
	"testing"
)

func TestParseJSONLogAndFieldFilter(t *testing.T) {
	line := `{"level":"error","service":"checkout","status":502,"msg":"upstream timeout","nested":{"a":1}}`
	fields, pretty, ok := ParseJSONLog(line)
	if !ok {
		t.Fatal("expected JSON line to be parsed")
	}
	if fields["service"] != "checkout" {
		t.Fatalf("service = %v", fields["service"])
	}
	if !strings.Contains(pretty, "\n  \"service\": \"checkout\"") {
		t.Fatalf("unexpected pretty JSON: %s", pretty)
	}

	pairs := JSONFieldPairs(fields, 6)
	if len(pairs) < 3 {
		t.Fatalf("pairs = %+v", pairs)
	}
	if pairs[0] != [2]string{"level", "error"} || pairs[1] != [2]string{"service", "checkout"} || pairs[2] != [2]string{"status", "502"} {
		t.Fatalf("unexpected priority pairs: %+v", pairs)
	}

	if !MatchesJSONField(line, "status", "502") || !MatchesJSONField(line, "service", "CHECKOUT") {
		t.Fatal("expected MatchesJSONField to match")
	}
	if MatchesJSONField(line, "service", "billing") || MatchesJSONField("plain text line", "service", "checkout") {
		t.Fatal("expected MatchesJSONField to return false")
	}

	if _, _, ok := ParseJSONLog("not json at all"); ok {
		t.Fatal("expected plain text to not parse as JSON")
	}
}
