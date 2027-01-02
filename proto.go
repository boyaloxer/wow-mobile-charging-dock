// Copyright (C) 2026 boyaloxer
// SPDX-License-Identifier: GPL-2.0-only

package main

// WoWSims' simulator speaks protocol buffers. This reads its .proto files, which come with each version, and turns JSON into messages and back. So a new
// version brings its own language along, and nothing here has to be built anew for it.

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

type pbField struct {
	name, kind string // as in JSON; a scalar, or the full name of a message or an enum
	num        int
	many       bool
	key        string // of a map: the kind of its keys
}
type pbMessage struct {
	byName map[string]*pbField
	byNum  map[int]*pbField
}
type pbSchema struct {
	messages map[string]*pbMessage
	enums    map[string]map[string]int
}

var pbToken = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|[A-Za-z_][\w.]*|-?[\d.][\w.]*|[{}\[\]()<>=;,]|\S`)
var pbComment = regexp.MustCompile(`(?s)/\*.*?\*/|//[^\n]*`)
var pbScalar = map[string]int{"double": 1, "float": 5, "int32": 0, "int64": 0, "uint32": 0, "uint64": 0, "sint32": 0, "sint64": 0, "bool": 0, "string": 2, "bytes": 2, "fixed32": 5, "fixed64": 1}

func camel(s string) string {
	b := strings.Builder{}
	up := false
	for _, c := range s {
		if c == '_' {
			up = true
		} else if up && c >= 'a' && c <= 'z' {
			b.WriteRune(c - 32)
			up = false
		} else {
			b.WriteRune(c)
			up = false
		}
	}
	return b.String()
}

func readProto(files []string) (s *pbSchema, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("a .proto file couldn't be read: %v", r)
		}
	}()
	s = &pbSchema{map[string]*pbMessage{}, map[string]map[string]int{}}
	for _, f := range files {
		quiet := pbComment.ReplaceAllString(f, " ")
		s.read(pbToken.FindAllString(quiet, -1))
	}
	for name, m := range s.messages { // what is each kind: looked up from the inside out
		for _, f := range m.byName {
			if _, ok := pbScalar[f.kind]; ok {
				continue
			}
			found := ""
			for at := name; ; {
				if k := strings.TrimPrefix(at+"."+f.kind, "."); s.messages[k] != nil || s.enums[k] != nil {
					found = k
					break
				}
				if at == "" {
					break
				}
				at = at[:max(0, strings.LastIndex(at, "."))]
			}
			if found == "" {
				if strings.HasPrefix(f.kind, "google.") || strings.HasPrefix(f.kind, "proto.") && s.messages[f.kind[6:]] == nil && s.enums[f.kind[6:]] == nil {
					delete(m.byName, f.name)
					delete(m.byNum, f.num)
					continue
				}
				found = strings.TrimPrefix(f.kind, "proto.")
				if s.messages[found] == nil && s.enums[found] == nil {
					return nil, fmt.Errorf("a .proto file names %s, which isn't there", f.kind)
				}
			}
			f.kind = found
		}
	}
	return s, nil
}

func (s *pbSchema) read(t []string) {
	i := 0
	skip := func() { // to the end of a statement, whatever is in it
		for deep := 0; i < len(t); i++ {
			switch t[i] {
			case "{", "[", "(":
				deep++
			case "}", "]", ")":
				if deep--; deep == 0 && t[i] == "}" {
					i++
					if i < len(t) && t[i] == ";" {
						i++
					}
					return
				}
			case ";":
				if deep == 0 {
					i++
					return
				}
			}
		}
	}
	var message func(name string)
	enum := func(name string) {
		e := map[string]int{}
		for i++; t[i] != "}"; {
			if t[i] == "option" || t[i] == "reserved" {
				skip()
			} else if t[i] == ";" {
				i++
			} else {
				n, err := strconv.Atoi(t[i+2])
				if err != nil {
					panic(err)
				}
				e[t[i]] = n
				skip()
			}
		}
		i++
		s.enums[name] = e
	}
	field := func(m *pbMessage) {
		f := &pbField{}
		if t[i] == "repeated" {
			f.many = true
			i++
		} else if t[i] == "optional" {
			i++
		}
		if t[i] == "map" {
			f.key, f.kind = t[i+2], t[i+4]
			f.many = true
			i += 6
		} else {
			f.kind = strings.TrimPrefix(t[i], ".")
			i++
		}
		n, err := strconv.Atoi(t[i+2])
		if err != nil {
			panic(err)
		}
		f.name, f.num = camel(t[i]), n
		skip()
		m.byName[f.name], m.byNum[f.num] = f, f
	}
	message = func(name string) {
		m := &pbMessage{map[string]*pbField{}, map[int]*pbField{}}
		s.messages[name] = m
		for i++; t[i] != "}"; {
			switch t[i] {
			case ";":
				i++
			case "message":
				i += 2
				message(name + "." + t[i-1])
			case "enum":
				i += 2
				enum(name + "." + t[i-1])
			case "option", "reserved", "extensions", "extend":
				skip()
			case "oneof":
				for i += 3; t[i] != "}"; {
					if t[i] == "option" {
						skip()
					} else {
						field(m)
					}
				}
				i++
			default:
				field(m)
			}
		}
		i++
	}
	for i < len(t) {
		switch t[i] {
		case "message":
			i += 2
			message(t[i-1])
		case "enum":
			i += 2
			enum(t[i-1])
		default:
			skip()
		}
	}
}

// ---- JSON to a message. What the message doesn't know is left out, as WoWSims' own page does it.
func (s *pbSchema) encode(name string, v any) ([]byte, error) {
	m := s.messages[name]
	o, ok := v.(obj)
	if m == nil || !ok {
		return nil, fmt.Errorf("%s isn't there", name)
	}
	var in []*pbField
	for k := range o {
		if f := m.byName[k]; f != nil && o[k] != nil {
			in = append(in, f)
		}
	}
	sort.Slice(in, func(i, j int) bool { return in[i].num < in[j].num })
	var b []byte
	for _, f := range in {
		var err error
		if b, err = s.field(b, f, o[f.name]); err != nil {
			return nil, fmt.Errorf("%s.%w", name, err)
		}
	}
	return b, nil
}
func (s *pbSchema) wire(kind string) int {
	if w, ok := pbScalar[kind]; ok {
		return w
	}
	if s.enums[kind] != nil {
		return 0
	}
	return 2
}
func (s *pbSchema) field(b []byte, f *pbField, v any) ([]byte, error) {
	tag := func(b []byte, wire int) []byte { return binary.AppendUvarint(b, uint64(f.num)<<3|uint64(wire)) }
	bytes := func(b, x []byte) []byte { return append(binary.AppendUvarint(tag(b, 2), uint64(len(x))), x...) }
	if f.key != "" {
		o, ok := v.(obj)
		if !ok {
			return nil, fmt.Errorf("%s: not a map", f.name)
		}
		keys := []string{}
		for k := range o {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			var key any = k
			if f.key == "bool" {
				key = k == "true"
			}
			e, err := s.field(nil, &pbField{name: f.name, kind: f.key, num: 1}, key)
			if err == nil {
				e, err = s.field(e, &pbField{name: f.name, kind: f.kind, num: 2}, o[k])
			}
			if err != nil {
				return nil, err
			}
			b = bytes(b, e)
		}
		return b, nil
	}
	w := s.wire(f.kind)
	if f.many {
		l, ok := v.(list)
		if !ok {
			return nil, fmt.Errorf("%s: not a list", f.name)
		}
		one := &pbField{name: f.name, kind: f.kind, num: f.num}
		if w != 2 {
			var all []byte
			for _, x := range l {
				var err error
				if all, err = s.scalar(all, one, x); err != nil {
					return nil, err
				}
			}
			if len(all) > 0 {
				b = bytes(b, all)
			}
			return b, nil
		}
		for _, x := range l {
			var err error
			if b, err = s.field(b, one, x); err != nil {
				return nil, err
			}
		}
		return b, nil
	}
	if s.messages[f.kind] != nil {
		x, err := s.encode(f.kind, v)
		if err != nil {
			return nil, err
		}
		return bytes(b, x), nil
	}
	if w == 2 {
		x, ok := v.(string)
		if !ok || f.kind == "bytes" {
			return nil, fmt.Errorf("%s: not a text", f.name)
		}
		return bytes(b, []byte(x)), nil
	}
	return s.scalar(tag(b, w), f, v)
}
func (s *pbSchema) scalar(b []byte, f *pbField, v any) ([]byte, error) {
	var n float64
	switch x := v.(type) {
	case float64:
		n = x
	case int:
		n = float64(x)
	case bool:
		if f.kind != "bool" {
			return nil, fmt.Errorf("%s: a yes or no for a number", f.name)
		}
		if x {
			n = 1
		}
	case string:
		if e := s.enums[f.kind]; e != nil {
			i, ok := e[x]
			if !ok {
				return nil, fmt.Errorf("%s: no %s", f.name, x)
			}
			n = float64(i)
		} else if i, err := strconv.ParseInt(x, 10, 64); err == nil && s.wire(f.kind) == 0 {
			return binary.AppendUvarint(b, uint64(i)), nil
		} else if n, err = strconv.ParseFloat(x, 64); err != nil {
			return nil, fmt.Errorf("%s: not a number", f.name)
		}
	default:
		return nil, fmt.Errorf("%s: not a number", f.name)
	}
	switch s.wire(f.kind) {
	case 1:
		if f.kind != "double" {
			return binary.LittleEndian.AppendUint64(b, uint64(n)), nil
		}
		return binary.LittleEndian.AppendUint64(b, math.Float64bits(n)), nil
	case 5:
		if f.kind != "float" {
			return binary.LittleEndian.AppendUint32(b, uint32(n)), nil
		}
		return binary.LittleEndian.AppendUint32(b, math.Float32bits(float32(n))), nil
	}
	if strings.HasPrefix(f.kind, "sint") {
		i := int64(n)
		return binary.AppendUvarint(b, uint64(i<<1)^uint64(i>>63)), nil
	}
	return binary.AppendUvarint(b, uint64(int64(n))), nil
}

// ---- a message to JSON's kinds of values. Enums stay numbers.
var errCut = errors.New("the simulator's answer is cut off")

func (s *pbSchema) decode(name string, b []byte) (obj, error) {
	if m := s.messages[name]; m != nil {
		return s.decodeAs(m, b)
	}
	return nil, fmt.Errorf("%s isn't there", name)
}
func (s *pbSchema) decodeAs(m *pbMessage, b []byte) (obj, error) {
	out := obj{}
	for len(b) > 0 {
		t, n := binary.Uvarint(b)
		if n <= 0 {
			return nil, errCut
		}
		b = b[n:]
		var raw []byte
		var u uint64
		w := int(t & 7)
		switch w {
		case 0:
			if u, n = binary.Uvarint(b); n <= 0 {
				return nil, errCut
			}
			b = b[n:]
		case 1, 5:
			n = map[int]int{1: 8, 5: 4}[w]
			if len(b) < n {
				return nil, errCut
			}
			raw, b = b[:n], b[n:]
		case 2:
			l, n := binary.Uvarint(b)
			if n <= 0 || l > uint64(len(b)-n) {
				return nil, errCut
			}
			raw, b = b[n:n+int(l)], b[n+int(l):]
		default:
			return nil, errCut
		}
		f := m.byNum[int(t>>3)]
		if f == nil {
			continue
		}
		if f.key != "" {
			e, err := s.decodeAs(&pbMessage{byNum: map[int]*pbField{1: {name: "k", kind: f.key, num: 1}, 2: {name: "v", kind: f.kind, num: 2}}}, raw)
			if err != nil {
				return nil, err
			}
			all, _ := out[f.name].(obj)
			if all == nil {
				all = obj{}
				out[f.name] = all
			}
			k := e["k"]
			if x, ok := k.(float64); ok {
				k = id(x)
			}
			if k == nil {
				k = map[bool]string{true: "", false: "0"}[f.key == "string"]
			}
			v := e["v"]
			if v == nil {
				if v = any(0.0); s.messages[f.kind] != nil {
					v = obj{}
				}
			}
			all[fmt.Sprint(k)] = v
			continue
		}
		var v any
		if s.messages[f.kind] != nil {
			x, err := s.decode(f.kind, raw)
			if err != nil {
				return nil, err
			}
			v = x
		} else if f.kind == "string" || f.kind == "bytes" {
			v = string(raw)
		} else if w == 2 { // many numbers in one
			l, _ := out[f.name].(list)
			for len(raw) > 0 {
				x, n := s.number(f.kind, raw)
				if n <= 0 {
					return nil, errCut
				}
				l, raw = append(l, x), raw[n:]
			}
			out[f.name] = l
			continue
		} else if w == 0 {
			v = s.fromVarint(f.kind, u)
		} else {
			v, _ = s.number(f.kind, raw)
		}
		if f.many {
			l, _ := out[f.name].(list)
			out[f.name] = append(l, v)
		} else {
			out[f.name] = v
		}
	}
	return out, nil
}
func (s *pbSchema) fromVarint(kind string, u uint64) any {
	switch {
	case kind == "bool":
		return u != 0
	case strings.HasPrefix(kind, "uint"):
		return float64(u)
	case strings.HasPrefix(kind, "sint"):
		return float64(int64(u>>1) ^ -int64(u&1))
	}
	return float64(int64(u))
}
func (s *pbSchema) number(kind string, b []byte) (any, int) {
	switch s.wire(kind) {
	case 1:
		if len(b) < 8 {
			return nil, 0
		}
		u := binary.LittleEndian.Uint64(b)
		if kind != "double" {
			return float64(u), 8
		}
		return math.Float64frombits(u), 8
	case 5:
		if len(b) < 4 {
			return nil, 0
		}
		u := binary.LittleEndian.Uint32(b)
		if kind != "float" {
			return float64(u), 4
		}
		return float64(math.Float32frombits(u)), 4
	}
	u, n := binary.Uvarint(b)
	return s.fromVarint(kind, u), n
}
