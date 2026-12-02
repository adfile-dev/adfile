// Package age encrypts a file with a passphrase or to the keys of a key
// file, in the armored format of age, so that the age tool reads it too.
package age

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"filippo.io/age"
	"filippo.io/age/armor"
)

// ErrPassphrase is the error of a passphrase that does not open the file.
var ErrPassphrase = errors.New("incorrect passphrase")

// binaryHeader is how a file of age begins where it is not armored, as
// the age tool writes one without its -a.
const binaryHeader = "age-encryption.org/v1\n"

// IsEncrypted reports whether data is a file of age: one [Encrypt]
// wrote, which is armored, or one the age tool wrote, armored or not.
func IsEncrypted(data []byte) bool {
	return isArmored(data) || bytes.HasPrefix(data, []byte(binaryHeader))
}

func isArmored(data []byte) bool {
	return bytes.HasPrefix(data, []byte(armor.Header))
}

// reader returns what reads a file of age, armored or not.
func reader(data []byte) io.Reader {
	if isArmored(data) {
		return armor.NewReader(bytes.NewReader(data))
	}
	return bytes.NewReader(data)
}

// IsPassphrase reports whether data is a file encrypted with a
// passphrase, and not to a key.
func IsPassphrase(data []byte) bool {
	// The file says how it is encrypted to whatever is asked to open
	// it.
	var kind kindIdentity
	age.Decrypt(reader(data), &kind)
	return kind.passphrase
}

// kindIdentity opens nothing and keeps what it was asked to open.
type kindIdentity struct {
	passphrase bool
}

// Unwrap implements [age.Identity].
func (k *kindIdentity) Unwrap(stanzas []*age.Stanza) ([]byte, error) {
	for _, s := range stanzas {
		if s.Type == "scrypt" {
			k.passphrase = true
		}
	}
	return nil, age.ErrIncorrectIdentity
}

// Encrypt returns data encrypted with the passphrase, as text.
func Encrypt(data []byte, passphrase string) ([]byte, error) {
	recipient, err := age.NewScryptRecipient(passphrase)
	if err != nil {
		return nil, err
	}
	return encrypt(data, recipient)
}

func encrypt(data []byte, recipients ...age.Recipient) ([]byte, error) {
	var buf bytes.Buffer
	a := armor.NewWriter(&buf)
	w, err := age.Encrypt(a, recipients...)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(data); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	if err := a.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Decrypt returns what [Encrypt] was given. The error of a passphrase that
// is not the file's is [ErrPassphrase].
func Decrypt(data []byte, passphrase string) ([]byte, error) {
	identity, err := age.NewScryptIdentity(passphrase)
	if err != nil {
		return nil, err
	}
	return decrypt(data, ErrPassphrase, identity)
}

// decrypt opens data with the identities. The error where none of them
// opens it is noMatch.
func decrypt(data []byte, noMatch error, identities ...age.Identity) ([]byte, error) {
	r, err := age.Decrypt(reader(data), identities...)
	if _, ok := errors.AsType[*age.NoIdentityMatchError](err); ok {
		return nil, noMatch
	}
	if err != nil {
		return nil, fmt.Errorf(
			"decrypt: %w",
			err,
		)
	}
	return io.ReadAll(r)
}

// ErrKey is the error of a key that does not open the file.
var ErrKey = errors.New("the file is not encrypted to the key")

// Key is the keys of an age key file, as age-keygen writes one: what a
// file is encrypted to in place of a passphrase, and opened with.
type Key struct {
	identities []age.Identity
	recipients []age.Recipient
}

// ParseKey returns the keys a key file has. A file with a key of a
// kind that is held elsewhere, as a plugin's is, is an error: a file is
// encrypted to every key of the file, and such a key cannot be asked
// what to encrypt to.
func ParseKey(data []byte) (*Key, error) {
	identities, err := age.ParseIdentities(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	k := &Key{
		identities: identities,
	}
	for _, identity := range identities {
		switch i := identity.(type) {
		case *age.X25519Identity:
			k.recipients = append(k.recipients, i.Recipient())
		case *age.HybridIdentity:
			k.recipients = append(k.recipients, i.Recipient())
		default:
			return nil, fmt.Errorf(
				"a key of the kind %T is not taken",
				identity,
			)
		}
	}
	return k, nil
}

// Encrypt returns data encrypted to the keys, as text.
func (k *Key) Encrypt(data []byte) ([]byte, error) {
	return encrypt(data, k.recipients...)
}

// Decrypt returns what [Key.Encrypt] was given. The error of keys the
// file is not encrypted to is [ErrKey].
func (k *Key) Decrypt(data []byte) ([]byte, error) {
	return decrypt(data, ErrKey, k.identities...)
}
