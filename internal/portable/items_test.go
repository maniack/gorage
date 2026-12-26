package portable

import (
	"crypto/ed25519"
	"testing"
	"time"

	"filippo.io/age"
)

// unseal is what the rescuer's program does.
func unseal(community, name string, locked []byte, server ed25519.PublicKey, key age.Identity) ([]byte, time.Time, error) {
	opened, err := OpenItem(name, locked, key)
	if err != nil {
		return nil, time.Time{}, err
	}
	return CheckOpened(community, name, opened, server)
}

func TestSealedItems(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	_, forger, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	owner, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	stranger, err := age.GenerateHybridIdentity()
	if err != nil {
		t.Fatal(err)
	}
	at := time.Unix(1_800_000_000, 0).UTC()
	seal := func(key ed25519.PrivateKey) []byte {
		t.Helper()
		data, err := Seal("maple", "person:a", []byte("hello"), key, []age.Recipient{owner.Recipient()}, at)
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	good := seal(priv)
	data, when, err := unseal("maple", "person:a", good, pub, owner)
	if err != nil || string(data) != "hello" || !when.Equal(at) {
		t.Fatalf("%q %v %v", data, when, err)
	}
	for _, c := range []struct {
		what, community, name string
		data                  []byte
		key                   age.Identity
	}{
		{"another person's item", "maple", "person:b", good, owner},
		{"another community's item", "oak", "person:a", good, owner},
		{"an item made by the backup", "maple", "person:a", seal(forger), owner},
		{"another key", "maple", "person:a", good, stranger},
		{"a cut item", "maple", "person:a", good[:len(good)-1], owner},
	} {
		if _, _, err := unseal(c.community, c.name, c.data, pub, c.key); err == nil {
			t.Errorf("%s was opened", c.what)
		}
	}
}
