package live2d

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"regexp"
	"slices"
)

var (
	errStale = errors.New("live2d/stale")
	shelfKey = regexp.MustCompile("^[a-f0-9]{32}$")
)

// The local receipt lives outside character/ and runtime/. Neither a ZIP nor
// the stage can supply an installation identity. Read just these small receipts
// for the list, then validate the selected model before any move.
type Character struct {
	Key      string `json:"key"`
	Name     string `json:"name"`
	Author   string `json:"author"`
	Revision string `json:"revision"`
	Shelved  int64  `json:"shelved"`
	Ticket   string `json:"ticket,omitempty"`
}

const receipt = "shelf.json"

func readCharacter(dir *os.Root) (Character, error) {
	var c Character
	stat, err := dir.Lstat(receipt)
	if errors.Is(err, fs.ErrNotExist) {
		return c, errNotInstalled
	}
	if err != nil || stat.Size() > 2*maxJSONBytes {
		return c, errStorage
	}
	file, err := openFile(dir, receipt, stat)
	if err != nil {
		return c, err
	}
	defer file.Close()
	if json.NewDecoder(io.LimitReader(file, stat.Size())).Decode(&c) != nil || !shelfKey.MatchString(c.Key) {
		return c, errStorage
	}
	return c, nil
}

func (c Character) ticket(current *Pack) string {
	var active string
	if current != nil {
		active = current.Revision
	}
	// Re-shelving the same model invalidates an old confirmation.
	token := fmt.Sprintf("%s:%s:%s:%d", active, c.Key, c.Revision, c.Shelved)
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}

func Shelf(root string, current *Pack) ([]Character, error) {
	home, err := openHome(root, false)
	if err == errNotInstalled {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer home.Close()
	return characters(home, current)
}

func characters(home *os.Root, current *Pack) ([]Character, error) {
	shelf, err := openDirectory(home, "shelf")
	if err == errNotInstalled {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer shelf.Close()
	entries, err := fs.ReadDir(shelf.FS(), ".")
	if err != nil {
		return nil, errStorage
	}
	var list []Character
	for _, entry := range entries {
		if !entry.IsDir() || !shelfKey.MatchString(entry.Name()) {
			continue
		}
		dir, err := openDirectory(shelf, entry.Name())
		if err != nil {
			continue
		}
		c, err := readCharacter(dir)
		dir.Close()
		if err == nil && c.Key == entry.Name() {
			c.Ticket = c.ticket(current)
			list = append(list, c)
		}
	}
	slices.SortStableFunc(list, func(a, b Character) int { return cmp.Compare(b.Shelved, a.Shelved) })
	return list, nil
}

// Add keeps the current companion. Install is still the explicit replacement
// used by both the companion and single-model tavern cards.
func Add(ctx context.Context, root, source string, current *Pack) (*Pack, error) {
	if current == nil || current.Problem != "" {
		return nil, errStale
	}
	return installPack(ctx, root, source, root, runtimePin, current)
}

func Activate(ctx context.Context, root string, current *Pack, ticket string) error {
	return changeShelf(ctx, root, current, ticket, runtimePin, false)
}

func RemoveShelved(ctx context.Context, root string, current *Pack, ticket string) error {
	return changeShelf(ctx, root, current, ticket, runtimePin, true)
}

func changeShelf(ctx context.Context, root string, current *Pack, ticket, pin string, remove bool) error {
	home, err := openHome(root, false)
	if err != nil {
		return err
	}
	defer home.Close()
	list, err := characters(home, current)
	if err != nil {
		return err
	}
	index := slices.IndexFunc(list, func(c Character) bool { return c.Ticket == ticket })
	if index < 0 {
		return errStale
	}
	target := list[index]
	path := "shelf/" + target.Key
	dir, err := openDirectory(home, path)
	if err != nil {
		return err
	}
	pack, err := validatePack(ctx, dir, pin)
	if err == nil && (pack.info.Revision != target.Revision || pack.info.Name != target.Name || pack.info.Author != target.Author) {
		err = errStale
	}
	// A damaged pack must still be removable by its local identity. A link
	// or a read failure never authorizes either activation or removal.
	if remove && damaged(err) {
		err = nil
	}
	if err == nil {
		err = inspectFiles(dir, io.Discard)
	}
	dir.Close()
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return errCancelled
	}
	if remove {
		if home.RemoveAll("pack.trash") != nil || home.Rename(path, "pack.trash") != nil {
			return errStorage
		}
		_ = home.RemoveAll("pack.trash")
		return nil
	}
	if current == nil {
		if home.Rename(path, "pack") != nil {
			return errStorage
		}
		return nil
	}
	if current.Problem != "" {
		return errStale
	}
	return promote(home, current, target.Key)
}
