package integration

import (
	"strings"
	"testing"
)

func TestEditContract(t *testing.T) {
	old := strings.Repeat("a", 40)
	base := map[string]string{"gone": "100755 blob " + old}
	paths := []string{"gone", "new"}
	wire := `{"version":2,"files":[{"path":"gone","before":"100755:` + old + `","mode":"delete","data":null},{"path":"new","before":"absent","mode":"100644","data":""}]}`
	edits, err := decodeEdits(paths, []byte(wire), base)
	if err != nil || len(edits) != 2 || edits[0].Data != nil || edits[1].Data == nil || len(edits[1].Data) != 0 {
		t.Fatal("distinguish deletion and empty file", edits, err)
	}
	one := `{"version":2,"files":[{"path":"gone","before":"100755:` + old + `","mode":"delete","data":null}]}`
	if _, err := decodeEdits(paths[:1], []byte(one), base); err != nil {
		t.Fatal("single deletion", err)
	}
	for _, bad := range []string{
		wire + "\n", strings.Replace(wire, "100755:", "100644:", 1), strings.Replace(wire, old, strings.Repeat("b", 40), 1),
		strings.Replace(wire, "100644", "120000", 1), strings.Replace(wire, "100644", "160000", 1),
		strings.Replace(wire, `"data":""`, `"data":null`, 1), strings.Replace(wire, "null", `""`, 1),
		strings.Replace(wire, `"mode":"delete"`, `"mode":"100644","mode":"delete"`, 1),
		strings.Replace(wire, `"mode":"100644","data":""`, `"mode":"delete","data":null`, 1),
		strings.Replace(wire, "new", "gone", 1), strings.Replace(wire, `"version":2`, `"version":1`, 1),
	} {
		if _, err := decodeEdits(paths, []byte(bad), base); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	if _, err := decodeEdits([]string{"new", "gone"}, []byte(wire), base); err == nil {
		t.Fatal("reordered")
	}
	legacy, err := decodeOutput(paths[:1], []byte(one))
	if err != nil || string(legacy[0].Data) != one {
		t.Fatal("legacy single file reinterpreted")
	}
}
