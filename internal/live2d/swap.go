package live2d

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"time"
)

const fallback = "pack.fallback"

func saveNote(home *os.Root, name string, data []byte) error {
	temp := name + ".tmp"
	if err := home.Remove(temp); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errStorage
	}
	f, err := home.OpenFile(temp, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600)
	if err != nil {
		return errStorage
	}
	defer home.Remove(temp)
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if f.Close() != nil || err != nil || home.Rename(temp, name) != nil {
		return errStorage
	}
	return nil
}

func promote(home *os.Root, current *Pack, chosen string) error {
	// A prior replacement may have succeeded before cleaning up its backup.
	// It must not win over this swap's recovery target.
	if home.RemoveAll("pack.previous") != nil {
		return errStorage
	}
	if err := home.Mkdir("shelf", 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return errStorage
	}
	shelf, err := openDirectory(home, "shelf")
	if err != nil {
		return err
	}
	defer shelf.Close()
	live, err := openDirectory(home, "pack")
	if err != nil {
		return err
	}
	outgoing, err := readCharacter(live)
	live.Close()
	if err == errNotInstalled {
		var id [16]byte
		rand.Read(id[:])
		outgoing.Key = hex.EncodeToString(id[:])
	} else if err != nil {
		return err
	}
	if _, err := shelf.Lstat(outgoing.Key); !errors.Is(err, fs.ErrNotExist) {
		return errStorage
	}
	outgoing.Name, outgoing.Author = current.Name, current.Author
	outgoing.Revision, outgoing.Shelved = current.Revision, time.Now().UnixNano()
	data, err := json.Marshal(outgoing)
	if err != nil || len(data) > 2*maxJSONBytes || saveNote(home, "pack/"+receipt, data) != nil {
		return errStorage
	}
	// If a switch stops between renames, finish selecting the requested
	// character. For a new import, restore the last known-good one instead.
	next, recovery := "shelf/"+chosen, chosen
	if chosen == "" {
		next, recovery = "pack.staging", outgoing.Key
	}
	if err := saveNote(home, fallback, []byte(recovery)); err != nil {
		return err
	}
	destination := "shelf/" + outgoing.Key
	if home.Rename("pack", destination) != nil {
		return errStorage
	}
	if home.Rename(next, "pack") != nil {
		if home.Rename(destination, "pack") == nil {
			_ = home.Remove(fallback)
		}
		return errStorage
	}
	_ = home.Remove(fallback)
	return nil
}

func recoverSwap(home *os.Root) error {
	note, err := home.Lstat(fallback)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return errStorage
	}
	if !note.Mode().IsRegular() {
		return errUnsafe
	}
	if _, err := home.Lstat("pack"); errors.Is(err, fs.ErrNotExist) {
		file, err := openFile(home, fallback, note)
		if err != nil {
			return err
		}
		data, err := io.ReadAll(io.LimitReader(file, 33))
		file.Close()
		if err != nil || !shelfKey.Match(data) {
			return errUnsafe
		}
		shelf, err := openDirectory(home, "shelf")
		if err != nil {
			return errStorage
		}
		stat, err := shelf.Lstat(string(data))
		shelf.Close()
		if err != nil || !stat.IsDir() || home.Rename("shelf/"+string(data), "pack") != nil {
			return errStorage
		}
	} else if err != nil {
		return errStorage
	}
	if home.RemoveAll("pack.staging") != nil || home.Remove(fallback) != nil {
		return errStorage
	}
	return nil
}
