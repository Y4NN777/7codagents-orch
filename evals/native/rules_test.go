package main

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestRuleFormats(t *testing.T) {
	rows := rules()
	a, err := renderRules("json", rows)
	if err != nil {
		t.Fatal(err)
	}
	b, err := renderRules("toon", rows)
	if err != nil {
		t.Fatal(err)
	}
	var canonical []rule
	if err := json.Unmarshal([]byte(a), &canonical); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(b, "\n")
	if lines[0] != "[12]{id,option,operation,value}:" || len(lines) != 13 {
		t.Fatal(b)
	}
	for i, line := range lines[1:] {
		r := canonical[i]
		if !reflect.DeepEqual(strings.Split(strings.TrimPrefix(line, "  "), ","), []string{r.ID, r.Option, r.Operation, r.Value}) {
			t.Fatal(i, line)
		}
	}
	for _, bad := range []string{"a,b", "x\ny", "true", "1", "a:b", ""} {
		rows[0].Value = bad
		if _, err := renderRules("toon", rows); err == nil {
			t.Fatal(bad)
		}
	}
	if _, err := renderRules("yaml", rules()); err == nil {
		t.Fatal("unexpected format")
	}
}
