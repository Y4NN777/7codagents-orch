//go:build !linux

package execution

import (
	"context"
	"time"
)

func Run(context.Context, Spec, Observe) (Record, error)  { return Record{}, ErrUnsupported }
func Inspect(Identity) (string, error)                    { return "uncertain", ErrUnsupported }
func Stop(context.Context, Identity, time.Duration) error { return ErrUnsupported }
func Lock(string) (func(), error)                         { return nil, ErrUnsupported }
