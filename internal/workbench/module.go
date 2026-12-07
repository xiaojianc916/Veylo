package workbench

import (
	"context"

	"veylo/internal/base/db"
)

// Module is the contract every feature and bundled extension implements. The
// composition root constructs modules explicitly, contributes their static
// interface before the registry freezes, then starts them; stopping happens in
// reverse order. A module with no interface contributes nothing.
type Module interface {
	Name() string
	// Migrations are the tables this module owns. They run before the module
	// is constructed.
	Migrations() []db.Migration
	Contribute(r *Registry)
	// Start must return within the plan's two seconds; slow work belongs in a
	// goroutine it owns.
	Start(ctx context.Context) error
	// Stop must respect ctx's deadline.
	Stop(ctx context.Context) error
}
