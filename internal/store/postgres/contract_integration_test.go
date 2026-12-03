//go:build integration

package postgres

import (
	"testing"

	"github.com/riita10069/slidev-spot/internal/store/storetest"
)

// The PostgreSQL store keeps the contract the SQLite store keeps, each
// scenario on a fresh database.
func TestContract(t *testing.T) {
	storetest.Run(t, func(t *testing.T) storetest.Store {
		s, _ := openTest(t)
		return s
	})
}
