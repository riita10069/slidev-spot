package decks

// For the tests in package decks_test.
type Entry = entry

var TGZ = tgz

// SetMaxSlidesBytes lowers the slides.md limit until the test ends.
func SetMaxSlidesBytes(t interface{ Cleanup(func()) }, n int64) {
	old := maxSlidesBytes
	maxSlidesBytes = n
	t.Cleanup(func() { maxSlidesBytes = old })
}
