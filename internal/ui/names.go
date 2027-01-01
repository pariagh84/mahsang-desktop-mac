package ui

import (
	"strings"
	"unicode"

	"golang.org/x/text/language"
	"golang.org/x/text/language/display"

	"mahsang/internal/model"
)

// clipboardSource is the Provider of servers the user pasted in.
const clipboardSource = "Clipboard"

// describe turns a raw config label, which is often a jumble of flags, ads and
// addresses, into a flag, a title and a second line.
func describe(c model.Config) (flag, title, sub string) {
	code, rest := splitFlag(strings.Map(visible, c.Name))
	rest = strings.Trim(strings.Join(strings.Fields(rest), " "), " |-_·•:,/\u200c\u200d\ufe0f")
	if !strings.ContainsFunc(rest, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
		rest = "" // only symbols
	}
	kind := protocolName(c.Protocol)
	// Names in the public lists are mostly ads, so without a flag they only go on
	// the second line. Servers the user added keep their own names.
	flag, title = "🌐", "Unknown location"
	switch {
	case c.IsServerless():
		title, kind = "Direct, without a server", "Opens blocked sites only"
	case c.Provider == clipboardSource && rest != "":
		title = rest
	}
	if code != "" {
		if region, err := language.ParseRegion(code); err == nil {
			if name := display.English.Regions().Name(region); name != "" {
				flag, title = flagOf(code), name
			}
		}
	}
	if rest == "" || rest == title {
		rest = c.Provider
	}
	return flag, title, kind + " · " + rest
}

// visible turns characters that draw nothing into spaces; some lists pad names
// with them. Joiners stay, because Persian text and emoji need them.
func visible(r rune) rune {
	switch {
	case r == '\u200c' || r == '\u200d' || r == '\ufe0f':
		return r
	case r == '\u3164' || r == '\u115f' || r == '\u1160' || r == '\uffa0' || r == '\u2800' || !unicode.IsGraphic(r):
		return ' '
	}
	return r
}

func protocolName(p string) string {
	switch p {
	case "VMESS":
		return "VMess"
	case "TROJAN":
		return "Trojan"
	case "SHADOWSOCKS":
		return "Shadowsocks"
	}
	return p
}

const regionalA = '\U0001F1E6' // flag emoji are two letters from this block

// splitFlag returns the country code of the first flag emoji in s and s with
// every flag removed.
func splitFlag(s string) (code, rest string) {
	var out strings.Builder
	runes := []rune(s)
	letter := func(i int) bool { return i < len(runes) && runes[i] >= regionalA && runes[i] < regionalA+26 }
	for i := 0; i < len(runes); i++ {
		if letter(i) && letter(i+1) {
			if code == "" {
				code = string([]rune{'A' + runes[i] - regionalA, 'A' + runes[i+1] - regionalA})
			}
			i++
			out.WriteByte(' ')
			continue
		}
		out.WriteRune(runes[i])
	}
	return code, out.String()
}

func flagOf(code string) string {
	return string([]rune{regionalA + rune(code[0]-'A'), regionalA + rune(code[1]-'A')})
}
