package age

import (
	"bytes"
	"errors"
	"testing"

	"filippo.io/age"
)

// TestKey holds that a file encrypted to the keys of a key file is
// opened with any of them and with no other, and says of itself that no
// passphrase opens it.
func TestKey(t *testing.T) {
	x25519, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	hybrid, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	other, err := age.GenerateX25519Identity()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string

		// file is the key file the data is encrypted to, and with the
		// key file it is opened with.
		file string
		with string

		expErr error
	}{
		{
			name: "the key it was encrypted to",
			file: "# a key\n" + x25519.String() + "\n",
			with: x25519.String() + "\n",
		},
		{
			name: "a key that outlasts quantum computers",
			file: hybrid.String() + "\n",
			with: hybrid.String() + "\n",
		},
		{
			name: "one of the two keys it was encrypted to",
			file: x25519.String() + "\n" + other.String() + "\n",
			with: other.String() + "\n",
		},
		{
			name:   "another key",
			file:   x25519.String() + "\n",
			with:   other.String() + "\n",
			expErr: ErrKey,
		},
		{
			name:   "another kind of key",
			file:   x25519.String() + "\n",
			with:   hybrid.String() + "\n",
			expErr: ErrKey,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			key, err := ParseKey([]byte(test.file))
			if err != nil {
				t.Fatal(err)
			}
			data, err := key.Encrypt([]byte("secret"))
			if err != nil {
				t.Fatal(err)
			}
			if !IsEncrypted(data) {
				t.Errorf("encrypted: false; want true")
			}
			if IsPassphrase(data) {
				t.Errorf("passphrase: true; want false")
			}
			with, err := ParseKey([]byte(test.with))
			if err != nil {
				t.Fatal(err)
			}
			act, err := with.Decrypt(data)
			if !errors.Is(err, test.expErr) {
				t.Fatalf("error: %v; want %v", err, test.expErr)
			}
			if exp := "secret"; err == nil && string(act) != exp {
				t.Errorf("data: %q; want %q", act, exp)
			}
		})
	}
}

func TestPassphrase(t *testing.T) {
	data, err := Encrypt([]byte("secret"), "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !IsPassphrase(data) {
		t.Errorf("passphrase: false; want true")
	}
	act, err := Decrypt(data, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if exp := "secret"; string(act) != exp {
		t.Errorf("data: %q; want %q", act, exp)
	}
	if _, err := Decrypt(data, "battery staple"); !errors.Is(err, ErrPassphrase) {
		t.Errorf("error: %v; want %v", err, ErrPassphrase)
	}
}

// TestBinary holds that a file the age tool wrote without armor is read
// as one it wrote with.
func TestBinary(t *testing.T) {
	recipient, err := age.NewScryptRecipient("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	w, err := age.Encrypt(&buf, recipient)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write([]byte("secret")); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	if !IsEncrypted(data) {
		t.Errorf("encrypted: false; want true")
	}
	if !IsPassphrase(data) {
		t.Errorf("passphrase: false; want true")
	}
	act, err := Decrypt(data, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if exp := "secret"; string(act) != exp {
		t.Errorf("data: %q; want %q", act, exp)
	}
}

func TestParseKey(t *testing.T) {
	if _, err := ParseKey([]byte("no key\n")); err == nil {
		t.Errorf("error: nil; want one of what is no key file")
	}
}
