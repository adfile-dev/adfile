package relay

import (
	"errors"
	"flag"
	"fmt"
	"strconv"

	"adfile.dev/adfile/internal/flagvars"
)

// MinSecretLen is the least bytes a secret may have: HMAC-SHA256 wants a
// key of 256 bits, and a shorter one is guessed sooner.
const MinSecretLen = 32

// Keys are the secrets a relay signs tokens with, each by its number. A
// token says the number of the one it was signed with, so that a relay
// that has a new secret still takes the tokens of the one before.
type Keys map[uint8][]byte

// Signing are a relay's keys and which of them signs.
type Signing struct {
	Keys Keys

	// Key is the number of the key new tokens are signed with.
	Key uint8
}

// Validate reports what is wrong with the keys.
func (s *Signing) Validate() error {
	if len(s.Keys) == 0 {
		return errors.New("no keys")
	}
	if _, has := s.Keys[s.Key]; !has {
		return fmt.Errorf(
			"signing key %d is not among the keys",
			s.Key,
		)
	}
	return nil
}

// DefineSigningFlags defines the flags of a relay's keys. The keys are
// secrets, and are not for a command line; which of them signs is none,
// as every token says it.
func DefineSigningFlags(s *Signing, fs *flag.FlagSet) {
	fs.Var(
		flagvars.MapVar(&s.Keys, asKeyID, asSecret),
		"token-keys",
		"`id:secret` pairs, separated by commas, of the keys a token may"+
			" be signed with: a number up to 255 and a secret of 32 bytes"+
			" or more",
	)
	fs.Var(
		flagvars.ConvFuncVar(&s.Key, asKeyID),
		"token-signing-key",
		"`id` of the key new tokens are signed with, which is one of the"+
			" token keys",
	)
}

func asKeyID(s string) (uint8, error) {
	n, err := strconv.ParseUint(s, 10, 8)
	if err != nil {
		return 0, err
	}
	return uint8(n), nil
}

func asSecret(s string) ([]byte, error) {
	if len(s) < MinSecretLen {
		// The secret is not said, and neither is how long it is not.
		return nil, fmt.Errorf(
			"secret is shorter than %d bytes",
			MinSecretLen,
		)
	}
	return []byte(s), nil
}
