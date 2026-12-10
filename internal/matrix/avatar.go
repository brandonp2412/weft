package matrix

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"

	"maunium.net/go/mautrix/id"
)

const avatarLimit = 2 << 20

// RoomAvatar returns the bytes of a room avatar. Avatars are small and public
// within the room, so they are kept in the user cache directory between runs.
func (b *Backend) RoomAvatar(ctx context.Context, uri string) ([]byte, error) {
	sum := sha256.Sum256([]byte(uri))
	var cached string
	if dir, err := os.UserCacheDir(); err == nil && strings.HasPrefix(uri, "mxc://") {
		cached = filepath.Join(dir, "weft", "avatars", hex.EncodeToString(sum[:]))
		if data, err := os.ReadFile(cached); err == nil {
			return data, nil
		}
	}
	data, err := b.downloadMedia(ctx, id.ContentURIString(uri), nil, avatarLimit)
	if err != nil {
		return nil, err
	}
	if cached != "" && os.MkdirAll(filepath.Dir(cached), 0o700) == nil {
		_ = os.WriteFile(cached, data, 0o600)
	}
	return data, nil
}
