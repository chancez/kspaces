package spaces

import (
	"crypto/rand"
	"slices"
)

// A space's ID names it for as long as its host keeps it, through renames and a change of directory, which
// its name and Key do not: a program in one of its windows finds its space by it, see placeVars. It is
// random, as cm's session IDs are, rather than a counter, so one recorded outside kspaces never resolves to
// another space once the spaces file is lost or replaced.

// spaceIDAlphabet is cm's session IDs': lowercase, no vowels, nor 0, 1, i, l or o, so an ID is read off a
// screen and typed back without mistakes and spells no word.
const spaceIDAlphabet = "23456789abcdefghjkmnpqrstvwxyz"

// spaceIDLen is how many characters an ID has: 30^8 is 6.6e11, and a host keeps tens of spaces.
const spaceIDLen = 8

// NewSpaceID is the ID to give a, random, replaced in tests by one of a's key, see TestIDs.
var NewSpaceID = func(KeptSpace) string {
	b := make([]byte, spaceIDLen)
	for i := range b {
		var r [1]byte
		// Rejection sampling, so every character is as likely: 240 is the largest multiple of 30 under 256.
		for {
			rand.Read(r[:])
			if r[0] < 240 {
				break
			}
		}
		b[i] = spaceIDAlphabet[int(r[0])%len(spaceIDAlphabet)]
	}
	return string(b)
}

// giveIDs gives each of spaces with no ID one no other has.
func giveIDs(spaces []KeptSpace) {
	for i := range spaces {
		if spaces[i].ID != "" {
			continue
		}
		// Bounded, so a source handing out one ID again cannot hang; random ones collide all but never.
		for range 8 {
			id := NewSpaceID(spaces[i])
			if !slices.ContainsFunc(spaces, func(a KeptSpace) bool { return a.ID == id }) {
				spaces[i].ID = id
				break
			}
		}
	}
}

// TestIDs has NewSpaceID give a space "id:" and its key, so a test knows the ID a space gets.
func TestIDs() {
	NewSpaceID = func(a KeptSpace) string { return "id:" + a.Key() }
}
