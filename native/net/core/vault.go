package core

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
)

// disk stores one identity, everything encrypted with AES-256-GCM. The key comes from a master key that the system keeps
// for us: the Keychain on Apple devices, and the user's Windows account on Windows.
type disk struct {
	dir    string
	key    *ecdsa.PrivateKey
	public []byte
	aead   cipher.AEAD
}

func seal(k cipher.AEAD, plain []byte, about string) []byte {
	iv := random(12)
	return k.Seal(iv, iv, plain, []byte(about))
}

func unseal(k cipher.AEAD, b []byte, about string) ([]byte, error) {
	if len(b) < 28 {
		return nil, errors.New("too short")
	}
	return k.Open(nil, b[:12], b[12:], []byte(about))
}

func newAEAD(key []byte) cipher.AEAD {
	b, err := aes.NewCipher(key)
	if err != nil {
		panic(err)
	}
	g, err := cipher.NewGCM(b)
	if err != nil {
		panic(err)
	}
	return g
}

func writeFile(path string, b []byte) error {
	f, err := os.OpenFile(path+".tmp", os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	err = errors.Join(err, f.Close())
	if err == nil {
		err = os.Rename(path+".tmp", path)
	}
	if err != nil {
		os.Remove(path + ".tmp")
		return err
	}
	if d, err := os.Open(filepath.Dir(path)); err == nil { // so that the new name survives a power cut; not every system can
		d.Sync()
		d.Close()
	}
	return nil
}

func openDisk(master []byte, dir, id string) (*disk, error) {
	raw, err := hkdf.Key(sha256.New, master, nil, "strata identity "+id, 32)
	if err != nil {
		return nil, err
	}
	d := &disk{dir: filepath.Join(dir, id), aead: newAEAD(raw)}
	if err := os.MkdirAll(filepath.Join(d.dir, "blobs"), 0700); err != nil {
		return nil, err
	}
	file := filepath.Join(d.dir, "key.bin")
	b, err := os.ReadFile(file)
	if err == nil {
		if b, err = unseal(d.aead, b, "key"); err != nil {
			return nil, err
		}
		k, err := x509.ParsePKCS8PrivateKey(b)
		if err != nil {
			return nil, err
		}
		d.key, _ = k.(*ecdsa.PrivateKey)
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	} else {
		if d.key, err = ecdsa.GenerateKey(elliptic.P256(), rand.Reader); err != nil {
			return nil, err
		}
		b, _ := x509.MarshalPKCS8PrivateKey(d.key)
		if err := writeFile(file, seal(d.aead, b, "key")); err != nil {
			return nil, err
		}
	}
	d.public, err = x509.MarshalPKIXPublicKey(&d.key.PublicKey)
	return d, err
}

func (d *disk) publicKey() []byte                  { return d.public }
func (d *disk) sign(digest []byte) ([]byte, error) { return ecdsa.SignASN1(rand.Reader, d.key, digest) }

func (d *disk) load() []byte {
	b, err := os.ReadFile(filepath.Join(d.dir, "store.bin"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err == nil {
		b, err = unseal(d.aead, b, "store")
	}
	if err != nil {
		panic(failure("Stored data is unreadable."))
	}
	return b
}

func (d *disk) save(b []byte) error {
	return writeFile(filepath.Join(d.dir, "store.bin"), seal(d.aead, b, "store"))
}

// ---- attachments: one file each, every piece sealed on its own and bound to its place ----

const sealedPiece = 12 + Piece + 16

var blobName = regexp.MustCompile(`^[0-9a-f]{32}$`)

func (d *disk) blob(name string) string {
	if !blobName.MatchString(name) {
		return filepath.Join(d.dir, "blobs", "none")
	}
	return filepath.Join(d.dir, "blobs", name)
}

func (d *disk) putPiece(name string, index int, b []byte) error {
	f, err := os.OpenFile(d.blob(name), os.O_CREATE|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteAt(seal(d.aead, b, name+"/"+strconv.Itoa(index)), int64(index)*sealedPiece)
	return errors.Join(err, f.Close())
}

func (d *disk) getPiece(name string, index int) ([]byte, error) {
	f, err := os.Open(d.blob(name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b := make([]byte, sealedPiece)
	n, err := f.ReadAt(b, int64(index)*sealedPiece)
	if err != nil && err != io.EOF {
		return nil, err
	}
	return unseal(d.aead, b[:n], name+"/"+strconv.Itoa(index))
}

func (d *disk) finishBlob(name string) error {
	f, err := os.OpenFile(d.blob(name), os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

func (d *disk) deleteBlob(name string) { os.Remove(d.blob(name)) }

func (d *disk) keepBlobs(names map[string]bool) {
	all, _ := os.ReadDir(filepath.Join(d.dir, "blobs"))
	for _, e := range all {
		if !names[e.Name()] {
			os.Remove(filepath.Join(d.dir, "blobs", e.Name()))
		}
	}
}

// ---- the wallet's recovery phrase, locked with something only the user can bring: a password, or Face ID or passcode ----

const phraseRounds = 600000

func (d *disk) phraseKey(secret string, salt []byte) (cipher.AEAD, error) {
	k, err := pbkdf2.Key(sha256.New, secret, salt, phraseRounds, 32)
	if err != nil {
		return nil, err
	}
	return newAEAD(k), nil
}

func (d *disk) putPhrase(words, secret string) error {
	salt := random(16)
	k, err := d.phraseKey(secret, salt)
	if err != nil {
		return err
	}
	return writeFile(filepath.Join(d.dir, "phrase.bin"), seal(d.aead, append(salt, seal(k, []byte(words), "phrase")...), "phrase"))
}

func (d *disk) getPhrase(secret string) (string, error) {
	b, err := os.ReadFile(filepath.Join(d.dir, "phrase.bin"))
	if err == nil {
		b, err = unseal(d.aead, b, "phrase")
	}
	if err != nil || len(b) < 16 {
		return "", errors.New("the wallet's key could not be read")
	}
	k, err := d.phraseKey(secret, b[:16])
	if err != nil {
		return "", err
	}
	b, err = unseal(k, b[16:], "phrase")
	return string(b), err
}

func (d *disk) forgetPhrase() error {
	if err := os.Remove(filepath.Join(d.dir, "phrase.bin")); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// eraseDisk deletes an identity's files, its key first. It makes no promise about what the storage chip itself still holds.
func eraseDisk(dir, id string) error {
	if !identityName.MatchString(id) {
		return errors.New("not an identity")
	}
	err := os.Remove(filepath.Join(dir, id, "key.bin"))
	if errors.Is(err, os.ErrNotExist) {
		err = nil
	}
	return errors.Join(err, os.RemoveAll(filepath.Join(dir, id)))
}
