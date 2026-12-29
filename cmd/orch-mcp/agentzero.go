//go:build agentzero

package main

import (
	"context"
	"github.com/Y4NN777/7codagents-orch/internal/mediation"
	"github.com/Y4NN777/7codagents-orch/internal/policy"
	"github.com/Y4NN777/7codagents-orch/providers/agentzero"
)

func init() {
	connectBridge = func(ctx context.Context, data []byte) (mediation.Adapter, error) {
		var config struct {
			Version    int    `json:"version"`
			Instance   string `json:"instance"`
			Generation string `json:"generation"`
			Socket     string `json:"socket"`
		}
		if policy.DecodeContract(data, &config) != nil || config.Version != 1 {
			return nil, mediation.ErrDenied
		}
		return agentzero.Connect(ctx, config.Socket, config.Instance, config.Generation)
	}
}
