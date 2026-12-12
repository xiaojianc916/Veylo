package workbench

import (
	"context"

	"veylo/internal/base/db"
)

type Module interface {
	Name() string
	Migrations() []db.Migration
	Contribute(r *Registry)
	// Start must return within the plan's two seconds; slow work belongs in a
	// goroutine it owns.
	Start(ctx context.Context) error
	Stop(ctx context.Context) error
}
