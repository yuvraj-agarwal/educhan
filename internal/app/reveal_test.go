package app

import (
	"bytes"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

// openSealed is the browser's half of sealReveal, as web/reveal.js does it.
func openSealed(key *ecdh.PrivateKey, sealed, context []byte) (revealDetails, error) {
	const pubLen, nonceLen = 65, 12
	if len(sealed) < pubLen+nonceLen {
		return revealDetails{}, errors.New("too short")
	}
	ephemeral, err := ecdh.P256().NewPublicKey(sealed[:pubLen])
	if err != nil {
		return revealDetails{}, err
	}
	shared, err := key.ECDH(ephemeral)
	if err != nil {
		return revealDetails{}, err
	}
	aead, err := revealAEAD(shared, sealed[:pubLen], key.PublicKey().Bytes())
	if err != nil {
		return revealDetails{}, err
	}
	plain, err := aead.Open(nil, sealed[pubLen:pubLen+nonceLen], sealed[pubLen+nonceLen:], context)
	if err != nil {
		return revealDetails{}, err
	}
	var out revealDetails
	return out, json.Unmarshal(plain, &out)
}

func revealKey(t *testing.T) *ecdh.PrivateKey {
	t.Helper()
	key, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return key
}

// What is sealed opens for the browser it was sealed to, in the place it was
// sealed for, and nowhere else.
func TestSealedDetailsOpenOnlyForTheirReader(t *testing.T) {
	key, other := revealKey(t), revealKey(t)
	details := revealDetails{Name: "Ana María O’Neil", Address: `a&b"<c>@iitb.ac.in`}
	place := revealContext("math", 7, "aaaaaaaa", "bbbbbbbb")

	sealed, err := sealReveal(details, key.PublicKey().Bytes(), place)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	got, err := openSealed(key, sealed, place)
	if err != nil || got != details {
		t.Fatalf("opened %+v (%v), want %+v", got, err, details)
	}
	if bytes.Contains(sealed, []byte("Ana")) || bytes.Contains(sealed, []byte("iitb")) {
		t.Error("the sealed details can be read without opening them")
	}

	if _, err := openSealed(other, sealed, place); err == nil {
		t.Error("another browser's key opened it")
	}
	for name, elsewhere := range map[string][]byte{
		"another board":        revealContext("phys", 7, "aaaaaaaa", "bbbbbbbb"),
		"another thread":       revealContext("math", 8, "aaaaaaaa", "bbbbbbbb"),
		"from somebody else":   revealContext("math", 7, "cccccccc", "bbbbbbbb"),
		"the other way around": revealContext("math", 7, "bbbbbbbb", "aaaaaaaa"),
	} {
		if _, err := openSealed(key, sealed, elsewhere); err == nil {
			t.Errorf("%s: it opened out of its place", name)
		}
	}

	again, err := sealReveal(details, key.PublicKey().Bytes(), place)
	if err != nil {
		t.Fatalf("seal again: %v", err)
	}
	if bytes.Equal(sealed, again) {
		t.Error("the same details sealed twice came out the same")
	}
}

// The stored length says nothing about who is in it, and the longest name with
// the longest address still fits.
func TestSealedDetailsAreAllOneLength(t *testing.T) {
	key := revealKey(t).PublicKey().Bytes()
	longest := revealDetails{
		// Four bytes a letter, and an address made of the characters JSON
		// has to write as two.
		Name:    strings.Repeat("𐐀", maxRevealNameLen),
		Address: strings.Repeat(`"`, maxEmailLocalLen) + "@" + strings.Repeat("d", maxEmailLen-maxEmailLocalLen-1),
	}
	want := 0
	for _, details := range []revealDetails{{Name: "Al"}, {Address: "a@iitb.ac.in"}, longest} {
		sealed, err := sealReveal(details, key, nil)
		if err != nil {
			t.Fatalf("seal %d+%d bytes: %v", len(details.Name), len(details.Address), err)
		}
		if want == 0 {
			want = len(sealed)
		}
		if len(sealed) != want {
			t.Errorf("sealed length = %d, want %d for everybody", len(sealed), want)
		}
	}
}

func TestRevealNameShown(t *testing.T) {
	for raw, want := range map[string]string{
		"Ana Sharma":             "Ana Sharma",
		"  Ana \t  Sharma\n":     "Ana Sharma",
		"Seán O'Brien-Ó Súilleb": "Seán O'Brien-Ó Súilleb",
		"J. R. Rao Jr.":          "J. R. Rao Jr.",
		"J.-P. Serre":            "J.-P. Serre",
		"K.M.S. Pillai":          "K.M.S. Pillai",
		"A.P.J. Abdul Kalam":     "A.P.J. Abdul Kalam",
		"अनन्या शर्मा":           "अनन्या शर्मा",
		"李小龍":                    "李小龍",
		"علی‌رضا":                "علی‌رضا",
		strings.Repeat("a", 40):  strings.Repeat("a", 40),
		strings.Repeat("ß ", 20): strings.TrimSpace(strings.Repeat("ß ", 20)),
	} {
		if got, err := revealNameShown(raw); err != nil || got != want {
			t.Errorf("revealNameShown(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	for what, raw := range map[string]string{
		"nothing":            "",
		"only spaces":        "  \t ",
		"no letter":          "- '",
		"only a mark":        "\u0301",
		"too long":           strings.Repeat("a", 41),
		"a phone number":     "Ana 9876543210",
		"other digits":       "Ana ९८७६",
		"a handle":           "@ana_s",
		"a link":             "ana.example.com",
		"a short link":       "t.me ana",
		"a link's end":       "ana.m.e.",
		"a slash":            "wa/ana",
		"markup":             "<b>Ana</b>",
		"a control":          "Ana\x00",
		"a direction switch": "Ana\u202e",
		"an emoji":           "Ana 🙂",
	} {
		if got, err := revealNameShown(raw); err == nil {
			t.Errorf("%s: revealNameShown(%q) = %q, want it refused", what, raw, got)
		}
	}
}

func TestRevealUntilIsAMidnight(t *testing.T) {
	kolkata := time.FixedZone("IST", 5*3600+1800)
	for _, tc := range []struct{ now, want time.Time }{
		{time.Date(2026, 12, 23, 17, 42, 9, 5, time.UTC), time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)},
		{time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC), time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)},
		// 02:00 on the 24th in India is still the 23rd in UTC.
		{time.Date(2026, 12, 24, 2, 0, 0, 0, kolkata), time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)},
	} {
		if got := revealUntil(tc.now, revealAskWindow); !got.Equal(tc.want) {
			t.Errorf("revealUntil(%v) = %v, want %v", tc.now, got, tc.want)
		}
	}
}

func TestActionMeter(t *testing.T) {
	now := time.Date(2026, 12, 23, 10, 20, 0, 0, time.UTC)
	m := newActionMeter(2, time.Hour)
	m.now = func() time.Time { return now }

	for i := 0; i < 2; i++ {
		if _, ok := m.take("a"); !ok {
			t.Fatalf("action %d refused, want 2 allowed", i+1)
		}
	}
	if wait, ok := m.take("a"); ok || wait != 40*time.Minute {
		t.Errorf("third action: allowed=%v wait=%v, want refused until the hour ends, in 40m", ok, wait)
	}
	if _, ok := m.take("b"); !ok {
		t.Error("one key's limit was applied to another")
	}
	m.giveBack("a")
	if _, ok := m.take("a"); !ok {
		t.Error("an action given back was still counted")
	}

	now = now.Add(time.Hour)
	if _, ok := m.take("a"); !ok {
		t.Error("the next hour starts with last hour's count")
	}
	m.sweepExpired()
	if len(m.counts) != 1 {
		t.Errorf("after the sweep the meter holds %d keys, want only this hour's", len(m.counts))
	}
}
