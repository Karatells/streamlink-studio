// Package backup is the file format of a backup: JSON, either readable or
// encrypted with a password (AES-256-GCM, the key comes from PBKDF2-SHA256).
package backup

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

const (
	app    = "streamlink-studio"
	format = 1

	iterations = 600_000
	maxIter    = 5_000_000 // a file must not keep the processor busy for minutes
	saltLen    = 16

	MinPassword = 8
)

// Errors as codes that the page translates.
var (
	ErrFile     = errors.New("backup_file")
	ErrNewer    = errors.New("backup_newer")
	ErrPassword = errors.New("backup_password")
	ErrShort    = errors.New("backup_short")
)

// File is what is saved. Data is either readable or in Sealed.
type File struct {
	App     string          `json:"app"`
	Format  int             `json:"format"`
	Version string          `json:"version"` // of the panel that wrote it
	Created time.Time       `json:"created"`
	Secrets bool            `json:"secrets"`
	Data    json.RawMessage `json:"data,omitempty"`
	KDF     *kdf            `json:"kdf,omitempty"`
	Nonce   []byte          `json:"nonce,omitempty"`
	Sealed  []byte          `json:"sealed,omitempty"`
}

type kdf struct {
	Name string `json:"name"`
	Iter int    `json:"iter"`
	Salt []byte `json:"salt"`
}

const kdfName = "pbkdf2-sha256"

// Write makes a file. With a password the data is encrypted.
func Write(version string, data any, password string) ([]byte, error) {
	b, err := json.Marshal(data)
	if err != nil {
		return nil, err
	}
	f := File{App: app, Format: format, Version: version, Created: time.Now().UTC().Truncate(time.Second)}
	if password == "" {
		f.Data = b
		return json.MarshalIndent(f, "", "  ")
	}
	if len([]rune(password)) < MinPassword {
		return nil, ErrShort
	}
	f.Secrets = true
	f.KDF = &kdf{Name: kdfName, Iter: iterations, Salt: make([]byte, saltLen)}
	_, _ = rand.Read(f.KDF.Salt)
	g, err := f.cipher(password)
	if err != nil {
		return nil, err
	}
	f.Nonce = make([]byte, g.NonceSize())
	_, _ = rand.Read(f.Nonce)
	f.Sealed = g.Seal(nil, f.Nonce, b, f.header())
	return json.MarshalIndent(f, "", "  ")
}

func (f *File) cipher(password string) (cipher.AEAD, error) {
	key, err := pbkdf2.Key(sha256.New, password, f.KDF.Salt, f.KDF.Iter, 32)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// header is the readable part: changing it makes the file invalid too.
func (f *File) header() []byte {
	return fmt.Appendf(nil, "%s|%d|%s|%d", f.App, f.Format, f.Version, f.Created.Unix())
}

// Read checks a file and returns it with its data. Without the right password
// the error is ErrPassword, and the File still says what it is.
func Read(b []byte, password string) (f File, data []byte, err error) {
	if json.Unmarshal(b, &f) != nil || f.App != app || f.Format < 1 {
		return File{}, nil, ErrFile
	}
	if f.Format > format {
		return f, nil, ErrNewer
	}
	if !f.Secrets {
		if len(f.Data) == 0 {
			return f, nil, ErrFile
		}
		return f, f.Data, nil
	}
	if f.KDF == nil || f.KDF.Name != kdfName || f.KDF.Iter < 1 || f.KDF.Iter > maxIter || len(f.KDF.Salt) < saltLen || len(f.Sealed) == 0 {
		return f, nil, ErrFile
	}
	if password == "" {
		return f, nil, ErrPassword
	}
	g, err := f.cipher(password)
	if err != nil || len(f.Nonce) != g.NonceSize() {
		return f, nil, ErrFile
	}
	if data, err = g.Open(nil, f.Nonce, f.Sealed, f.header()); err != nil {
		return f, nil, ErrPassword
	}
	return f, data, nil
}
