package sqlite

import (
	"testing"

	"github.com/riita10069/slidev-spot/internal/store/storetest"
)

// The SQLite store keeps the contract every deck store keeps; it is the
// reference the other backends are held to.
func TestContract(t *testing.T) {
	storetest.Run(t, func(t *testing.T) storetest.Store {
		s, _ := openTest(t)
		return s
	})
}
