package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

type rule struct {
	ID        string `json:"id"`
	Option    string `json:"option"`
	Operation string `json:"operation"`
	Value     string `json:"value"`
}

func rules() []rule {
	var rows []rule
	for i, v := range []string{"EMBER", "CEDAR", "SILVER", "RIVER", "MANGO", "PLUM", "PEAR", "JADE", "SUN", "LIME", "BIRCH", "MOSS"} {
		op := "prefix"
		if i%2 == 1 {
			op = "suffix"
		}
		rows = append(rows, rule{fmt.Sprintf("R%02d", i+1), "shout", op, v})
	}
	return rows
}

// Restricted TOON tabular array. Never interpolate arbitrary note text.
// Both formats reject unrepresentable cells before dispatch.
var atom = regexp.MustCompile("^[A-Za-z][A-Za-z0-9]*$")

func renderRules(format string, rows []rule) (string, error) {
	if len(rows) == 0 {
		return "", errors.New("empty table")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[%d]{id,option,operation,value}:", len(rows))
	for _, r := range rows {
		fields := []string{r.ID, r.Option, r.Operation, r.Value}
		for _, s := range fields {
			if !atom.MatchString(s) || s == "true" || s == "false" || s == "null" {
				return "", errors.New("unsafe table cell")
			}
		}
		b.WriteString("\n  " + strings.Join(fields, ","))
	}
	switch format {
	case "toon":
		return b.String(), nil
	case "json":
		data, err := json.Marshal(rows)
		return string(data), err
	default:
		return "", errors.New("unsupported context format")
	}
}
