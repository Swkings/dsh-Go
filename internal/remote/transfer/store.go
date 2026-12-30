package transfer

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"time"

	"github.com/Swkings/dsh-Go/internal/vault"
)

var (
	ErrStorage    = errors.New("backup/storage")
	ErrMissingKey = errors.New("backup/key-missing")
	ErrNotFound   = errors.New("backup/not-found")
	ErrReview     = errors.New("backup/review")
	ErrWrongPeer  = errors.New("backup/wrong-peer")
	ErrRecord     = errors.New("backup/record")
)

type Peer struct {
	Server      string `json:"server"`
	HostID      string `json:"hostId"`
	HostName    string `json:"hostName"`
	Fingerprint string `json:"fingerprint"`
	DeviceID    string `json:"deviceId"`
}

// Flutter persisted formatFingerprint(identityFingerprint(key)) in v1
// catalogs. Only ignore the two display separators in that exact format.
var dartFingerprint = regexp.MustCompile(`^[0-9A-F]{4} [0-9A-F]{4} [0-9A-F]{4}$`)

func (p Peer) fingerprint() string {
	fp := p.Fingerprint
	if dartFingerprint.MatchString(fp) {
		return fp[:4] + fp[5:9] + fp[10:]
	}
	return fp
}

func (p Peer) SameHost(other Peer) bool {
	return p.Server == other.Server && p.HostID == other.HostID && p.fingerprint() == other.fingerprint()
}

// ID lets a confirmation name the exact target without sending its device ID to JS.
func (p Peer) ID() string {
	b, _ := json.Marshal([]string{p.Server, p.HostID, p.fingerprint(), p.DeviceID})
	hash := sha256.Sum256(b)
	return hex.EncodeToString(hash[:])
}

type Backup struct {
	ID          string    `json:"id"`
	Source      Peer      `json:"source"`
	WorkspaceID string    `json:"workspaceId"`
	SessionID   string    `json:"sessionId"`
	Title       string    `json:"title"`
	Through     int64     `json:"throughSeq"`
	CreatedAt   time.Time `json:"createdAt"`
	Format      int       `json:"formatVersion"`
	TotalBytes  int64     `json:"totalBytes"`
	SHA256      string    `json:"sha256"`
}

// Dart writes a local DateTime without a UTC offset. New entries are saved in
// UTC so moving a catalog across time zones does not change their meaning.
func (b *Backup) UnmarshalJSON(data []byte) error {
	type fields Backup
	row := struct {
		*fields
		Created string `json:"createdAt"`
	}{fields: (*fields)(b)}
	if err := json.Unmarshal(data, &row); err != nil {
		return err
	}
	t, err := time.Parse(time.RFC3339Nano, row.Created)
	if err != nil {
		t, err = time.ParseInLocation("2006-01-02T15:04:05", row.Created, time.Local)
	}
	b.CreatedAt = t
	return err
}

type Restore struct {
	BackupID    string `json:"backupId"`
	Target      Peer   `json:"target"`
	WorkspaceID string `json:"workspaceId"`
	BatchID     string `json:"batchId"`
	RequestID   string `json:"requestId"`
	SessionID   string `json:"sessionId,omitempty"`
	PartialID   string `json:"partialSessionId,omitempty"`
	Attached    bool   `json:"workspaceAttached"`
}

type catalog struct {
	Version  int       `json:"version"`
	Backups  []Backup  `json:"backups"`
	Restores []Restore `json:"restores"`
}

type Store struct {
	catalog
	dir  string
	box  cipher.AEAD
	keys vault.Store
}

func newID() string {
	var buf [16]byte
	rand.Read(buf[:])
	return hex.EncodeToString(buf[:])
}

// Listing on a device without backups should never create a key or trigger a
// keychain prompt. Existing ciphertext must never be paired with a new key.
func Open(dir string, keys vault.Store) (*Store, error) {
	s := &Store{dir: dir, keys: keys, catalog: catalog{Version: 1, Backups: []Backup{}, Restores: []Restore{}}}
	path := filepath.Join(dir, "catalog.enc")
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return s, nil
	} else if err != nil {
		return nil, ErrStorage
	}
	if err := s.unlock(false); err != nil {
		return nil, err
	}
	raw, err := s.read("catalog.enc")
	if err != nil {
		return nil, err
	}
	var c catalog
	if json.Unmarshal(raw, &c) != nil || c.Version != 1 || c.Backups == nil || c.Restores == nil {
		return nil, ErrIntegrity
	}
	for _, b := range c.Backups {
		if id, err := hex.DecodeString(b.ID); err != nil || len(id) != 16 || b.Format != 1 {
			return nil, ErrIntegrity
		}
	}
	s.catalog = c
	return s, nil
}

func (s *Store) unlock(create bool) error {
	if s.box != nil {
		return nil
	}
	encoded, err := s.keys.Read()
	if err != nil {
		return err
	}
	if encoded == nil {
		if !create {
			return ErrMissingKey
		}
		key := make([]byte, 32)
		rand.Read(key)
		encoded = []byte(base64.StdEncoding.EncodeToString(key))
		if err = s.keys.Write(encoded); err != nil {
			return err
		}
	}
	key, err := base64.StdEncoding.DecodeString(string(encoded))
	if err != nil || len(key) != 32 {
		return ErrMissingKey
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return ErrStorage
	}
	// Match the v1 mobile format: 12-byte random nonce, ciphertext, 16-byte tag.
	s.box, err = cipher.NewGCMWithRandomNonce(block)
	return err
}

func (s *Store) read(name string) ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(s.dir, name))
	if err != nil {
		return nil, ErrStorage
	}
	plain, err := s.box.Open(nil, nil, data, nil)
	if err != nil {
		return nil, ErrIntegrity
	}
	return plain, nil
}

func (s *Store) write(name string, data []byte) error {
	if os.MkdirAll(s.dir, 0700) != nil {
		return ErrStorage
	}
	f, err := os.CreateTemp(s.dir, ".sealed-")
	if err != nil {
		return ErrStorage
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(s.box.Seal(nil, nil, data, nil)); err == nil {
		err = f.Sync()
	}
	if f.Close() != nil || err != nil || os.Rename(f.Name(), filepath.Join(s.dir, name)) != nil {
		return ErrStorage
	}
	return nil
}

func (s *Store) save(c catalog) error {
	raw, err := json.Marshal(c)
	if err != nil {
		return ErrStorage
	}
	if err = s.write("catalog.enc", raw); err != nil {
		return err
	}
	s.catalog = c
	// Persist the rename before a remote commit can be sent.
	if runtime.GOOS != "windows" {
		d, err := os.Open(s.dir)
		if err != nil {
			return ErrStorage
		}
		defer d.Close()
		if d.Sync() != nil {
			return ErrStorage
		}
	}
	return nil
}

func (s *Store) add(b Backup, p payload) error {
	name := b.ID + ".enc"
	if err := s.write(name, p.data); err != nil {
		return err
	}
	c := s.catalog
	c.Backups = append([]Backup{b}, c.Backups...)
	if err := s.save(c); err != nil {
		if _, ok := s.find(b.ID); !ok {
			_ = os.Remove(filepath.Join(s.dir, name))
		}
		return err
	}
	return nil
}

func (s *Store) find(id string) (Backup, bool) {
	for _, b := range s.Backups {
		if b.ID == id {
			return b, true
		}
	}
	return Backup{}, false
}

func (s *Store) Delete(id string) error {
	if _, ok := s.find(id); !ok {
		return ErrNotFound
	}
	c := s.catalog
	c.Backups = slices.DeleteFunc(slices.Clone(c.Backups), func(b Backup) bool { return b.ID == id })
	c.Restores = slices.DeleteFunc(slices.Clone(c.Restores), func(r Restore) bool { return r.BackupID == id })
	if err := s.save(c); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(s.dir, id+".enc")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return ErrStorage
	}
	return nil
}

func (s *Store) record(r Restore) error {
	c := s.catalog
	c.Restores = []Restore{r}
	for _, old := range s.Restores {
		if old.RequestID != r.RequestID {
			c.Restores = append(c.Restores, old)
		}
	}
	return s.save(c)
}

func (s *Store) Forget(id string) error {
	c := s.catalog
	c.Restores = slices.DeleteFunc(slices.Clone(c.Restores), func(r Restore) bool { return r.RequestID == id && r.SessionID == "" })
	if len(c.Restores) == len(s.Restores) {
		return ErrNotFound
	}
	return s.save(c)
}
