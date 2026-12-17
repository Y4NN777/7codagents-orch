package mission

import (
	"encoding/json"
	"os"
	"regexp"
	"testing"
)

// TestSchemaPatternsMatchDomain keeps schemas/mission.schema.json and the Go
// identifier rules aligned.
func TestSchemaPatternsMatchDomain(t *testing.T) {
	raw, err := os.ReadFile("../../schemas/mission.schema.json")
	if err != nil {
		t.Fatal(err)
	}
	type patternProp struct {
		Pattern string `json:"pattern"`
	}
	var schema struct {
		Properties struct {
			MissionID patternProp `json:"mission_id"`
			Goal      struct {
				Properties struct {
					Criteria struct {
						Items struct {
							Properties struct {
								CriterionID patternProp `json:"criterion_id"`
							} `json:"properties"`
						} `json:"items"`
					} `json:"acceptance_criteria"`
				} `json:"properties"`
			} `json:"goal"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	want := IDPattern()
	if got := schema.Properties.MissionID.Pattern; got != want {
		t.Fatalf("mission_id pattern = %q, want %q", got, want)
	}
	criterionPattern := schema.Properties.Goal.Properties.Criteria.Items.Properties.CriterionID.Pattern
	if criterionPattern != want {
		t.Fatalf("criterion_id pattern = %q, want %q", criterionPattern, want)
	}
	compiled, err := regexp.Compile(criterionPattern)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{"C-1", "C.1", "C_1", "a", string(make([]byte, 0))}
	for _, id := range ids {
		if id == "" {
			continue
		}
		if ValidID(id) != compiled.MatchString(id) {
			t.Fatalf("id %q: Go=%v schema=%v", id, ValidID(id), compiled.MatchString(id))
		}
	}
	for _, bad := range []string{"", ".C", "-C", "C 1", "01234567890123456789012345678901234567890123456789012345678901234"} {
		if ValidID(bad) || compiled.MatchString(bad) {
			t.Fatalf("bad id %q accepted: Go=%v schema=%v", bad, ValidID(bad), compiled.MatchString(bad))
		}
	}
}
