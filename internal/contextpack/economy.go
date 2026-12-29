package contextpack

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"math"
	"slices"
	"strings"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

var ErrHistory = errors.New("invalid economic evidence")

type Observation struct {
	ID       string  `json:"id"`
	Model    string  `json:"model"`
	Workload string  `json:"workload"`
	Basis    string  `json:"basis"`
	Format   string  `json:"format"`
	Mode     string  `json:"mode"`
	USD      float64 `json:"usd"`
	Verified bool    `json:"verified"`
}
type History struct {
	Workload, Basis string
	Focus           []string
	Rows            []Observation
}
type Estimate struct {
	Mode       string  `json:"mode"`
	Format     string  `json:"format"`
	Basis      string  `json:"basis"`
	Samples    int     `json:"samples"`
	Successes  int     `json:"successes"`
	PerSuccess float64 `json:"usd_per_success"`
}

func validBasis(s string) bool { return store.CostProvider(s) != "" }
func (h History) validate() error {
	if !mission.ValidID(h.Workload) || !validBasis(h.Basis) || len(h.Rows) > 10000 {
		return ErrHistory
	}
	ids := map[string]bool{}
	for _, v := range h.Rows {
		if v.ID == "" || ids[v.ID] || v.Model == "" || !mission.ValidID(v.Workload) || !validBasis(v.Basis) || !valid(v.Format) || !slices.Contains([]string{"full", "resend", "focused", "delta", "summary"}, strings.TrimSuffix(v.Mode, "+reports")) || v.USD < 0 || v.USD == 0 && !store.BilledBasis(v.Basis) || v.USD > 1e6 || math.IsNaN(v.USD) {
			return ErrHistory
		}
		ids[v.ID] = true
	}
	return nil
}
func ReadHistory(path, workload, basis string) (*History, error) {
	// Final bills require the SQLite receipt ledger, including explicit zeros.
	if store.BilledBasis(basis) {
		return nil, ErrHistory
	}
	b, e := localFile(path, 4<<20)
	if e != nil {
		return nil, ErrHistory
	}
	h := &History{Workload: workload, Basis: basis}
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		var v Observation
		d := json.NewDecoder(bytes.NewReader(sc.Bytes()))
		d.DisallowUnknownFields()
		if d.Decode(&v) != nil || d.Decode(new(Observation)) != io.EOF || store.BilledBasis(v.Basis) {
			return nil, ErrHistory
		}
		h.Rows = append(h.Rows, v)
	}
	if sc.Err() != nil || h.validate() != nil {
		return nil, ErrHistory
	}
	return h, nil
}

// Use the cost of failures as well as successes. Sparse or unreliable
// observations cannot drive automatic selection.
func (h History) estimate(model, format, mode string) *Estimate {
	v := Estimate{Format: format, Mode: mode, Basis: h.Basis}
	for _, r := range h.Rows {
		if r.Model != model || r.Workload != h.Workload || r.Basis != h.Basis || r.Format != format || r.Mode != mode {
			continue
		}
		v.Samples++
		v.PerSuccess += r.USD
		if r.Verified {
			v.Successes++
		}
	}
	if v.Successes < 2 || v.Successes*5 < v.Samples*4 {
		return nil
	}
	v.PerSuccess /= float64(v.Successes)
	return &v
}
