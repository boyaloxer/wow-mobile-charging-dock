// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only

package main

// A forum post as the phone shows it: from the forum's HTML to a list of plain lines, each with what it is.
//   k: h a heading, p a paragraph, l a point of a list (n: how deep, from 1), q a quote, r a line across
//   b: all of it is bold (a point that others hang on). i: all of it is slanted (what the developers say about a change)

import (
	"html"
	"regexp"
	"strconv"
	"strings"
)

var tagIn = regexp.MustCompile(`(?s)<!--.*?-->|<(/?)([a-zA-Z][a-zA-Z0-9]*)([^>]*)>`)
var spaces = regexp.MustCompile(`[ \t\r\n\x{00a0}]+`)

func textOnly(s string) string { return html.UnescapeString(tagIn.ReplaceAllString(s, " ")) }

// one line, without what the phone's letters don't have, and with nothing the game would take for a color or a picture
func plainText(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= 0x1f000, r >= 0xfe00 && r <= 0xfe0f, r >= 0x200b && r <= 0x200f, r >= 0xe000 && r <= 0xf8ff, r >= 0x2600 && r <= 0x27bf, r == 0x2060, r == 0xfeff:
			return -1
		case r == 0x2028 || r == 0x2029:
			return ' '
		}
		return r
	}, s)
	return strings.ReplaceAll(strings.TrimSpace(spaces.ReplaceAllString(s, " ")), "|", "||")
}
func short(s string, most int) string {
	r := []rune(s)
	if len(r) <= most {
		return s
	}
	s = string(r[:most])
	if i := strings.LastIndexByte(s, ' '); i > most/2 {
		s = s[:i]
	}
	return strings.TrimRight(s, " ,.;:|-") + "..."
}
func summary(body list) string {
	for _, k := range []string{"p", "l"} {
		for _, x := range body {
			if str(x, "k") == k && len(str(x, "t")) > 20 {
				return short(str(x, "t"), 150)
			}
		}
	}
	return ""
}

// Something to read, and not a name: as long as it is, with its quotation marks. Still only ever text for Lua.
type prose string

func (p prose) lua() string {
	var b strings.Builder
	for _, r := range short(string(p), 6000) {
		switch {
		case r < 32 || r == 127 || r == 0xFFFD || r == 0x2028 || r == 0x2029:
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		default:
			b.WriteRune(r)
		}
	}
	return `"` + b.String() + `"`
}
func readable(body list) list {
	out := make(list, len(body))
	for i, x := range body {
		o := obj{}
		if m, ok := x.(obj); ok {
			for k, v := range m {
				if s, ok := v.(string); ok && k == "t" {
					o[k] = prose(s)
				} else {
					o[k] = v
				}
			}
		}
		out[i] = o
	}
	return out
}

// the lines, and whether there were pictures
func blocks(cooked string) (out list, pics bool) {
	type level struct{ n int } // of a numbered list: how far it is
	var lists []*level
	var b strings.Builder
	kind, number := "p", ""
	quote, strong, em := 0, 0, 0
	size, bold, slant := 0, 0, 0
	inItem := 0
	var asides []bool
	flush := func() {
		t := plainText(b.String())
		b.Reset()
		if t != "" && len(out) < 400 {
			o := obj{"k": kind, "t": t}
			if quote > 0 {
				o["k"] = "q"
			} else if inItem > 0 && kind != "h" {
				o["k"], o["n"] = "l", float64(min(max(len(lists), 1), 5))
				if number != "" {
					o["t"] = number + t
				}
				number = ""
			}
			if bold >= size {
				if o["k"] == "p" {
					o["k"] = "h"
				} else if o["k"] == "l" {
					o["b"] = true
				}
			} else if slant >= size {
				o["i"] = true
			}
			out = append(out, o)
		}
		size, bold, slant = 0, 0, 0
	}
	text := func(s string) {
		s = html.UnescapeString(s)
		n := len(strings.TrimSpace(s))
		size += n
		if strong > 0 {
			bold += n
		}
		if em > 0 {
			slant += n
		}
		b.WriteString(s)
	}
	at := 0
	for _, m := range tagIn.FindAllStringSubmatchIndex(cooked, -1) {
		text(cooked[at:m[0]])
		at = m[1]
		if m[4] < 0 {
			continue
		}
		end, name, more := cooked[m[2]:m[3]] == "/", low(cooked[m[4]:m[5]]), cooked[m[6]:m[7]]
		step := 1
		if end {
			step = -1
		}
		switch name {
		case "strong", "b":
			strong = max(0, strong+step)
		case "em", "i":
			em = max(0, em+step)
		case "h1", "h2", "h3", "h4", "h5", "h6", "summary":
			flush()
			kind = "p"
			if !end {
				kind = "h"
			}
		case "ul", "ol":
			flush()
			if end {
				lists = lists[:max(0, len(lists)-1)]
			} else {
				l := &level{-1}
				if name == "ol" {
					l.n = 0
				}
				lists = append(lists, l)
			}
		case "li":
			flush()
			number = ""
			inItem = max(0, inItem+step)
			if !end && len(lists) > 0 && lists[len(lists)-1].n >= 0 {
				lists[len(lists)-1].n++
				number = strconv.Itoa(lists[len(lists)-1].n) + ". "
			}
		case "aside": // a quote has the name of who said it on top
			flush()
			if !end {
				asides = append(asides, strings.Contains(more, "quote"))
			} else if n := len(asides); n > 0 {
				if asides[n-1] {
					quote = max(0, quote-1)
				}
				asides = asides[:n-1]
				continue
			}
			if !end && asides[len(asides)-1] {
				quote++
			}
		case "blockquote":
			flush()
			quote = max(0, quote+step)
		case "p", "div", "br", "tr", "table", "details", "article", "header", "pre", "section":
			flush()
		case "td", "th":
			if end {
				text("   ")
			}
		case "hr":
			flush()
			if len(out) > 0 && str(out[len(out)-1], "k") != "r" {
				out = append(out, obj{"k": "r"})
			}
		case "img":
			if !strings.Contains(more, "emoji") && !strings.Contains(more, "avatar") && !strings.Contains(more, "site-icon") {
				pics = true
			}
		}
	}
	text(cooked[at:])
	flush()
	for len(out) > 0 && str(out[len(out)-1], "k") == "r" {
		out = out[:len(out)-1]
	}
	return out, pics
}
