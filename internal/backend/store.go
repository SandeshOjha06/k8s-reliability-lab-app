// Package backend implements the backend service: items stored in Redis,
// plus the admin switches used for fault injection.
package backend

import (
	"context"
	"errors"
)

// ErrNotFound is returned by Store.Get when the id has no stored value.
var ErrNotFound = errors.New("item not found")

// Store is where backend keeps items. Implementations must respect ctx: when
// its deadline passes or it is cancelled, they return promptly with an error.
type Store interface {
	Get(ctx context.Context, id string) (string, error)
	Set(ctx context.Context, id, value string) error
}
