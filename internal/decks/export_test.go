package decks

import "context"

// For the tests in package decks_test.
type Entry = entry

var TGZ = tgz

// ViewerForLink is the viewer the decks origin gets for the link of the id.
func (s *Service) ViewerForLink(ctx context.Context, linkID int64) (Viewer, error) {
	v, _, err := s.linkViewer(ctx, linkID)
	return v, err
}

// SetMaxSlidesBytes lowers the slides.md limit until the test ends.
func SetMaxSlidesBytes(t interface{ Cleanup(func()) }, n int64) {
	old := maxSlidesBytes
	maxSlidesBytes = n
	t.Cleanup(func() { maxSlidesBytes = old })
}
