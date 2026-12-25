package household

import "strings"

// Possessive is a name's English possessive, the same on every client: "Ada’s",
// "Chris’", "JAMES’". Only a final s or S takes the apostrophe alone, and a
// final apostrophe takes nothing. fixtures/possessive.json holds the cases
// every client checks.
func Possessive(name string) string {
	switch {
	case name == "", strings.HasSuffix(name, "’"), strings.HasSuffix(name, "'"):
		return name
	case strings.HasSuffix(name, "s"), strings.HasSuffix(name, "S"):
		return name + "’"
	}
	return name + "’s"
}

// DefaultName is the name of a household nobody named, from its owner's:
// "Ada’s house", "Chris’ house".
func DefaultName(owner string) string { return Possessive(owner) + " house" }
