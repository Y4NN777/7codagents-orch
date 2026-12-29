package contextpack

import (
	"crypto/sha256"
	"encoding/json"
	"maps"
	"os"
	"slices"
	"sync"

	"github.com/Y4NN777/7codagents-orch/internal/mission"
	"github.com/Y4NN777/7codagents-orch/internal/store"
)

// Cache is a single-entry render cache for one controller instance. Callers
// must retrieve an authorized snapshot even for hits. Never save it to disk.
type Cache struct {
	mu    sync.Mutex
	key   [32]byte
	value Result
}

func (c *Cache) Compile(m mission.Mission, notes []store.Note, o Options) (Result, error) {
	data, err := json.Marshal([]any{Version, os.Getuid(), m, notes, o})
	if err != nil {
		return Result{}, err
	}
	key := sha256.Sum256(data)
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.key != key || c.value.Version == "" {
		c.value = Result{}
		value, err := Compile(m, notes, o)
		if err != nil {
			return Result{}, err
		}
		c.key, c.value = key, value
	}
	result := c.value
	if result.Economy != nil {
		value := *result.Economy
		result.Economy = &value
	}
	result.Inputs = maps.Clone(result.Inputs)
	result.Sources = slices.Clone(result.Sources)
	result.Choices = slices.Clone(result.Choices)
	return result, nil
}
