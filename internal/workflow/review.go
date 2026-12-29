package workflow

import "github.com/Y4NN777/7codagents-orch/internal/provider"

// ConsistentOutputs recomputes the known values in a chained report.
// The caller checks the chain, tool identities and final acceptance digest.
// Browser bytes are unavailable here. A direct digest makes the value
// known again because its result is the input digest already in the report.
func (w Spec) ConsistentOutputs(results []Result) bool {
	if len(results) > len(w.Steps) {
		return false
	}
	value, known := w.Input, true
	for i, item := range results {
		s := w.Steps[i]
		if !s.valid() {
			return false
		}
		if item.Output == "" {
			return i == len(results)-1
		}
		var err error
		switch s.Tool {
		case "browser-dom":
			known = false
		case provider.Digest:
			value, known = item.Input, true
		case provider.Upper:
			if known {
				value, err = provider.Expected(s.Tool, value)
			}
		default:
			if known {
				value, err = s.transform(value)
			} else if (s.Tool == "contains" || s.Tool == "excludes") && item.Input != item.Output {
				return false
			}
		}
		if err != nil || known && digest(value) != item.Output {
			return false
		}
	}
	return true
}
